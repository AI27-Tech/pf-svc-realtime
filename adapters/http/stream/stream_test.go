package stream_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	rtclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/realtime"
	streamhttp "github.com/AI27-Tech/pf-svc-realtime/adapters/http/stream"
	"github.com/AI27-Tech/pf-svc-realtime/internal/connection"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// bucleInmediato es un doble de connection.Ejecutar que no bloquea: simula que
// el cliente se fue de inmediato (contexto cancelado), para que el handler emita
// las cabeceras SSE y vuelva sin colgar el test.
func bucleInmediato(ctx context.Context, s connection.Sumidero, l connection.Liveness, desalojo <-chan struct{}, deltas <-chan connection.Delta) error {
	return nil
}

func nuevoHandler() streamhttp.Handler {
	return streamhttp.NewHandler(connection.Liveness{Heartbeat: time.Second}, bucleInmediato)
}

// TestLastEventIDDaResync afirma que CUALQUIER Last-Event-ID produce
// 409 stream_resync_required en V1 (no hay registro durable de líneas, así que
// toda reanudación es irreanudable; ADR 28 §5). El código es idéntico sin
// importar si el valor es válido o malformado: sin oráculo.
func TestLastEventIDDaResync(t *testing.T) {
	h := nuevoHandler()

	for _, lastID := range []string{"abc.1.5", "basura-invalida", "x"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/stream", nil)
		req.Header.Set("Last-Event-ID", lastID)
		rec := httptest.NewRecorder()
		h.Abrir(rec, req)

		if rec.Code != http.StatusConflict {
			t.Fatalf("Last-Event-ID %q: status %d, quiere 409; cuerpo %s", lastID, rec.Code, rec.Body.String())
		}
		var e rtclient.Error
		if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
			t.Fatalf("decodificar Error: %v; cuerpo %s", err, rec.Body.String())
		}
		if e.Codigo != "stream_resync_required" {
			t.Fatalf("Last-Event-ID %q: codigo %q, quiere stream_resync_required", lastID, e.Codigo)
		}
	}
}

// servir levanta el handler detrás de un http.Server real (con otelhttp, como
// server.New) y un WriteTimeout corto, para que el plazo por petición del
// servidor sea observable en la prueba.
func servir(t *testing.T, h http.Handler, writeTimeout time.Duration) string {
	t.Helper()
	ts := httptest.NewUnstartedServer(otelhttp.NewHandler(h, "http.server"))
	ts.Config.WriteTimeout = writeTimeout
	ts.Start()
	t.Cleanup(ts.Close)
	return ts.URL
}

// TestLineaNuevaAbreConCabecerasSSE afirma que una conexión sin Last-Event-ID
// abre con 200 y las cabeceras SSE del contrato (text/event-stream, no-cache,
// X-Accel-Buffering: no), detrás de otelhttp: ahí el ResponseWriter es un
// wrapper y el plazo de escritura debe seguir soportado.
func TestLineaNuevaAbreConCabecerasSSE(t *testing.T) {
	h := nuevoHandler()
	url := servir(t, http.HandlerFunc(h.Abrir), time.Second)

	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("línea nueva: status %d, quiere 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q, quiere text/event-stream", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("Cache-Control = %q, quiere no-cache", cc)
	}
	if ab := resp.Header.Get("X-Accel-Buffering"); ab != "no" {
		t.Fatalf("X-Accel-Buffering = %q, quiere no", ab)
	}
}

// TestStreamSobreviveAlWriteTimeoutDelServidor: con WriteTimeout de 1 s (el
// análogo corto de los 30 s de server.New), un stream con latidos sigue
// entregando a los 3 s (DEC-186 #4).
func TestStreamSobreviveAlWriteTimeoutDelServidor(t *testing.T) {
	h := streamhttp.NewHandler(connection.Liveness{Heartbeat: 100 * time.Millisecond, Timeout: 300 * time.Millisecond}, connection.Ejecutar)
	url := servir(t, http.HandlerFunc(h.Abrir), time.Second)

	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	inicio := time.Now()
	r := bufio.NewReader(resp.Body)
	for time.Since(inicio) < 3*time.Second {
		linea, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("el stream se cortó a los %v: %v", time.Since(inicio), err)
		}
		_ = linea
	}
}

// TestClienteQueNoLeeTerminaConErrorDeEscritura: un cliente que deja de leer
// llena los búferes del socket y la escritura debe fallar por plazo, no colgar
// la goroutine. El WriteTimeout del servidor (30 s) no puede ser quien lo corte.
func TestClienteQueNoLeeTerminaConErrorDeEscritura(t *testing.T) {
	const timeout = 200 * time.Millisecond // plazo de escritura = 3 × 200 ms
	errc := make(chan error, 1)
	grande := make([]byte, 1<<20)
	llenar := func(ctx context.Context, s connection.Sumidero, l connection.Liveness, _ <-chan struct{}, _ <-chan connection.Delta) error {
		for {
			if err := s.EscribirDelta(connection.Delta{Dominio: grande}); err != nil {
				errc <- err
				return err
			}
		}
	}
	h := streamhttp.NewHandler(connection.Liveness{Heartbeat: time.Second, Timeout: timeout}, llenar)
	url := servir(t, http.HandlerFunc(h.Abrir), 30*time.Second)

	resp, err := http.Get(url) // y no se lee el cuerpo
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	select {
	case err := <-errc:
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("error = %v, quiere os.ErrDeadlineExceeded", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("la escritura a un cliente que no lee no falló dentro del plazo")
	}
}

// ocultaUnwrap es un wrapper de middleware sin Unwrap: el ResponseController no
// llega al ResponseWriter real y SetWriteDeadline falla con ErrNotSupported.
type ocultaUnwrap struct {
	http.ResponseWriter
	http.Flusher
}

// TestSinSoporteDePlazoResponde502: si un wrapper rompe el plazo de escritura,
// el handler lo dice (502, NewRoto) en vez de degradar en silencio al corte de 30 s.
func TestSinSoporteDePlazoResponde502(t *testing.T) {
	h := nuevoHandler()
	envuelto := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.Abrir(ocultaUnwrap{w, w.(http.Flusher)}, r)
	})
	url := servir(t, envuelto, time.Second)

	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status %d, quiere 502", resp.StatusCode)
	}
}
