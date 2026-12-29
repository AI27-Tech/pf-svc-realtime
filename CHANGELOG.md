# CHANGELOG

## 2026-12-29 13:35 — platform-go v0.1.20: emisor opcional `JWT_ISSUER` y rechazo del ID token

**Para quién:** quien llama a `realtime` con un token de Cognito y quien lo despliega. Con `pf-pkg-platform-go` v0.1.20 el verificador rechaza siempre un token con `token_use` distinto de `access`, así que el ID token de Cognito ya no abre el stream (DEC-188 #2). Con `JWT_ISSUER` definida, además, solo pasa el token cuyo `iss` es ese valor. Sin la variable el servicio arranca igual, acepta cualquier emisor y lo avisa una vez en el log, porque `argos-dev` todavía no la tiene. Un token sin `token_use` (Keycloak en local) sigue pasando (E4-T12).

**Cambios:**
- `go.mod`/`go.sum`: `pf-pkg-platform-go` v0.1.19 → v0.1.20. Ningún otro módulo `AI27-Tech` cambió. `golang-jwt/jwt/v5` pasa de indirecta a directa (misma versión, v5.3.1) porque la usa la prueba.
- `cmd/realtime/main.go`: `nuevoVerificador` lee `JWT_ISSUER` y, si tiene valor, pasa `auth.ConEmisor`. No usa `auth.ConTokenUseAccess`, que rechazaría los tokens de Keycloak.
- `cmd/realtime/main_test.go`: tokens RS256 firmados contra un JWKS de prueba. Con `JWT_ISSUER`: acepta el `iss` correcto, rechaza otro `iss` y rechaza el ID token. Sin la variable: acepta cualquier `iss`, rechaza el ID token y deja el aviso en el log.
- `README.md`: pin v0.1.20 y la variable `JWT_ISSUER` en la configuración.

**Verificación:** `gofmt`, `go build ./...`, `go vet ./...`, `go test ./...` y `arch-test@v0.1.19` (el del CI) en verde. Mutación: sin `ConEmisor`, falla el caso «con emisor: otro iss».

## 2026-12-23 12:00 — README al estado real de `pf-rt-d`

**Para quién:** quien se incorpora al repo o despliega `realtime`. El README decía «scaffold inicial» sin handler, con pin de contrato y arch-test viejos, sin listar la configuración y sin HTTPS ni plazo de escritura del SSE.

**Cambios:**
- `README.md`: Estado (handler SSE montado, `Workers()` aún vacío, pins `tracer.21` y platform-go `v0.1.19`), `adapters/http/stream`, qué monta `Routes`, plazo de escritura del SSE (`3 × max(timeout de liveness, latido)`), tabla de variables de entorno de `cmd/realtime` (con `HTTPS_ENABLED`, `REDIS_URL` con `rediss://` y `IDENTIDAD_BASE_URL` en `https://` por el listener interno `:9443`, DEC-186), `arch-test@v0.1.19` y resumen del CI.
- `CHANGELOG.md`: esta entrada.

## 2026-12-22 16:00 — platform-go v0.1.19: HTTPS opcional (DEC-186) y arch-test v0.1.19

**Para quién:** quien despliega `realtime` detrás del ALB. Con `HTTPS_ENABLED=true` el proceso sirve HTTPS con certificado autofirmado en memoria (TLS 1.2 mínimo); sin la variable sigue en HTTP. Un valor distinto de vacío, `true` o `false` hace fallar el arranque.

**Cambios:**
- `go.mod`/`go.sum`: `pf-pkg-platform-go` v0.1.18 → v0.1.19. Sin cambio de código; `go mod tidy` no movió ningún otro módulo.
- `.github/workflows/ci.yml`: el pin de `arch-test` pasa de `@v0.1.7` a `@v0.1.19`.
- Health checks del ALB por HTTPS sin validar el certificado (es autofirmado): `curl -fsk https://<host>:<puerto>/ready`.

**Verificación:** `gofmt`, `go vet ./...`, `go build ./...`, `go test -race ./...` y `arch-test@v0.1.19` en verde. Con el binario real de `cmd/realtime` (Redis local, JWKS falso, token RS256): con `HTTPS_ENABLED=true`, `/health` y `/ready` responden 200 y un stream SSE sigue vivo a los 40 s con 9 latidos, tanto por HTTP/2 (negociado por ALPN) como por HTTP/1.1. Sin la variable, todo por HTTP/1.1 (200, 8 latidos en 35 s) y HTTPS contra ese puerto falla el handshake.

## 2026-12-22 15:45 — SSE: plazo de escritura propio por conexión y platform-go v0.1.18

**Para quién:** quien consume `GET /api/v1/stream`. Antes, todo stream se cortaba a los 30 s aunque hubiera latidos: `server.New` fija `WriteTimeout: 30s` y Go lo cuenta una sola vez por petición (DEC-186 #4). Ahora el stream dura mientras el cliente lea.

**Cambios:**
- `adapters/http/stream/sumidero.go`: antes de cada escritura (delta, latido, `stream.stale`) renueva el plazo de escritura de la conexión con `http.NewResponseController(w).SetWriteDeadline(ahora + plazo)`. El `Flush` posterior a cada escritura ya existía y no se tocó.
- `adapters/http/stream/stream.go`: el plazo es `3 × max(Liveness.Timeout, Liveness.Heartbeat)` (21 s con los defaults de ADR 28 §6). El plazo limita lo que una sola escritura puede quedar bloqueada: si el búfer del socket se llena (cliente que no lee y deltas grandes), la escritura falla dentro de ese plazo y libera la goroutine. Con solo latidos (10 bytes) el búfer tarda mucho en llenarse; ahí la conexión se libera por la cancelación del contexto de la petición cuando el cliente cierra o el ALB corta por inactividad. Si el `ResponseWriter` no soporta el plazo (un wrapper sin `Unwrap`), el handler responde 502 `roto` al abrir y no degrada en silencio al corte de 30 s; lo registra a nivel Error con `motivo=sin_set_write_deadline`.
- `adapters/http/stream/stream_test.go`: pruebas con `http.Server` real, `WriteTimeout` de 1 s y `otelhttp` como en `server.New`: el stream sigue entregando a los 3 s; un cliente que no lee termina con `os.ErrDeadlineExceeded`; un wrapper sin `Unwrap` da 502.
- `go.mod`/`go.sum`: `pf-pkg-platform-go` v0.1.9 → v0.1.18. Compila sin cambios de código: realtime solo importa `bus`, `bus/memory`, `auth`, `config`, `errors`, `observability`, `redis`, `server` y `worker`, y la API que usa no cambió en el salto (reemisor movido a `bus` en v0.1.14, `Ready` de la difusión Redis en v0.1.18). El bus sigue en memoria. `otelhttp` pasa a dependencia directa porque lo usa la prueba. Pin de contratos sin cambio (`tracer.21`).

**Verificación:** `gofmt`, `go vet ./...`, `go build ./...`, `go test -race ./...` y `arch-test` (v0.1.7 del CI y v0.1.18) en verde. Mutaciones: sin renovar el plazo fallan las tres pruebas nuevas; renovándolo solo al abrir falla la de supervivencia. Con el binario real de `cmd/realtime` (Redis local, JWKS falso, token RS256): sin el arreglo el stream se cerró a los 32 s; con el arreglo seguía abierto a los 45 s (11 latidos).

## 2026-11-04 16:40 — platform-go v0.1.9: un token sin rol ni audiencia se rechaza

**Para quién:** quien llama a `realtime` con un token. Un token verificado que no trae claim `audiencia` ni `rol` ahora recibe 401 `no_autorizado`; antes se tomaba como audiencia Interno, que no se acota por tenant (DEC-129). Los tokens con `audiencia` explícita, con `rol` `cliente` o con cualquiera de los roles internos se comportan igual que antes.

**Cambios:**
- `go.mod`/`go.sum`: `pf-pkg-platform-go` v0.1.5 → v0.1.9 (PR #41 de platform-go). Sin cambio de código.

**Verificación:** `gofmt` limpio, `go vet ./...`, `go build ./...` (incluye `./cmd/...`), `go test ./...` sin BD (realtime no tiene pruebas de BD), `arch-test` (v0.1.7 del CI y v0.1.9) en verde. Ninguna prueba arma un token sin rol contra el `auth.Verifier` real (las que usan claims sin rol pasan por autenticadores falsos), así que no se tocó ningún fixture.

## 2026-10-28 — tracer.21: subir el pin de contrato

**Resumen:** se sube el pin de `pf-pkg-contracts` de `v0.1.0-tracer.9` a `v0.1.0-tracer.21` (+12 olas, el salto más grande). `realtime` usa solo la superficie SSE mínima congelada en tracer.9 (`GET /api/v1/stream`, `409 stream_resync_required`, DEC-090), que no cambió; el salto es aditivo. Solo `go.mod`/`go.sum`.

**Para quién:** alineación de versión de contrato con el resto del backend. No desbloquea el consumidor `intake` ni los frames de control, que siguen gated por DEC-090 (protocolo SSE sin congelar).

**Cambios:**
- `go.mod`/`go.sum`: `api-client-go` `v0.1.0-tracer.9` → `v0.1.0-tracer.21`.

**Verificación:** `go build/vet ./...`, `go test ./...` (2 paquetes ok), `gofmt` limpio, `arch-test` (v0.1.7) PASS. Sin renombres de enum (§8), pese al salto de 12 olas.

## 2026-10-27 — Alinear arch-test del CI a v0.1.7

**Para quién:** para el equipo. El CI de `realtime` quedó varias versiones atrás del tool de arquitectura (usaba `@v0.1.1`); el resto del backend ya corre `@v0.1.7`. Alinearlo evita que un cambio de regla se valide distinto aquí que en los demás repos.

**Cambios:**
- `.github/workflows/ci.yml`: sube el pin `arch-test@v0.1.1` → `@v0.1.7`.

**Verificado:** `go run .../tools/arch-test@v0.1.7 .` → `arch-test: OK` contra `realtime` (la regla de un `pf-svc-*` normal no cambió entre v0.1.1 y v0.1.7; v0.1.7 solo tocó la regla de `core`).

## 2026-10-22 — Handler SSE GET /api/v1/stream (E0-T9, superficie congelada tracer.9)

**Para quién:** para el cliente que abre la línea de entrega viva de `mensajeria`. El stream SSE ya se puede abrir y se mantiene vivo con latido, autorizado por token; antes `Routes()` no montaba ninguna ruta. Monta la superficie que ADR 28 tiene congelada; la entrega de deltas de dominio reales sigue fuera (intake sin cuerpo, DEC-090).

**Cambios:**
- `adapters/http/stream/stream.go` (nuevo): `Handler` para `GET /api/v1/stream`. Sin `Last-Event-ID` abre línea nueva (stream_id opaco, época 0), emite las cabeceras SSE del contrato (`text/event-stream`, `Cache-Control: no-cache`, `X-Accel-Buffering: no`) y corre el bucle de conexión. Con `Last-Event-ID` responde `409 stream_resync_required` idéntico para toda causa (en V1 no hay registro durable de líneas; ADR 28 §5, sin oráculo). No lee `?canales` (ADR 28 §7).
- `adapters/http/stream/sumidero.go` (nuevo): `sumideroSSE` implementa `connection.Sumidero` sobre `http.ResponseWriter`+`Flusher`: escribe frames SSE (`id`/`data`), latido como comentario, y `stream.stale`. Avanza el seq de transporte por delta; no toca el payload de dominio (ADR 28 §8).
- `realtime.go`: `Routes` monta el handler detrás de `auth.Middleware(Autenticador, authz.Proyeccion)`, que revalida el token y rechaza la sesión revocada en cada apertura. Sin `Autenticador` (standalone) no se monta: una ruta de stream sin verificación sería exponer sin autorizar.

**Alcance / qué NO entra:** la entrega real de deltas (intake), la codificación canónica del id SSE (se usa el shortcut `streamID.epoch.seq` ya presente), los eventos de control de línea más allá del latido, `GET /api/v1/conexiones`, y la emergencia. Todo eso sigue sin congelar fuera de tracer.9.

**Decisión reportada:** ADR 28 §7 dice que el servidor no acepta `?canales`, pero ninguna fuente define si debe **ignorarlo** o **rechazarlo**. El handler lo **ignora** (no lo lee), que respeta "no acepta" sin inventar una regla de error. Pendiente de confirmar con Producto/Arquitectura.

**Verificado:** `go build`/`vet` verde, `gofmt` limpio, `arch-test` OK. Tests (`stream_test.go`): `Last-Event-ID` válido y malformado dan ambos 409 `stream_resync_required`; una línea nueva abre 200 con las tres cabeceras SSE.

## 2026:10:16 17:13

**Resumen:** Scaffold inicial del microservicio `realtime` (E0-T9), el tercer deployable obligatorio de V1 (ADR 29). Superficie pública, puntos de cableado y `TODO`, sin lógica de entrega real. Fija el contrato en `v0.1.0-tracer.9` (superficie SSE mínima, DEC-090) y agrega el flujo de CI del backend.

**Contexto:** sigue el prompt `.scratch/backend-services-scaffold/08-realtime.md`, destrabado al publicarse `tracer.9`. Autoridad: `docs/arquitectura/services/realtime.md`, ADR 26/28/29. `realtime` no usa Postgres (realtime.md (e)): su único almacén es Redis, transitorio. Su única arista síncrona saliente es la restringida a `identidad` para revocación (DEC-051), siempre HTTP; el resto de entradas llega por el bus.

**Cambios:**
- `go.mod`: módulo `github.com/AI27-Tech/pf-svc-realtime`, Go 1.27; `pf-pkg-contracts v0.1.0-tracer.9` y `pf-pkg-platform-go v0.1.5` por versión exacta. Sin pgx (sin Postgres).
- `realtime.go`: `New`, `Routes`, `Workers` (sin `Consultas()`); `Pools` solo con Redis, `Deps` con autenticador JWT, `RevocacionPort`, `Subscriber`, `Broadcaster` y `Liveness`.
- `ports.go`: `RevocacionPort` de dos métodos (`ListarRevocadas`, `ObtenerSesion`), DEC-051.
- `internal/stream`: `StreamID`, `Epoch`, `TransportSeq` como tipos propios separados de cualquier cursor de dominio (P5); codificación/parseo de `Last-Event-ID` y código `stream_resync_required`, con su autochequeo.
- `internal/connection`: bucle `select` de cuatro ramas (cierre, desalojo, latido, delta) sobre `net/http`, sin framework; `Liveness` como configuración anunciada.
- `internal/authz`, `internal/intake`, `internal/sobre`, `internal/replay`: puntos de cableado y pasos documentados, cuerpo `TODO`.
- `adapters/http/revocacion`: adaptador HTTP del `RevocacionPort` sobre el cliente generado de `identidad`, con paginación del snapshot.
- `cmd/api` (standalone, I5) y `cmd/realtime` (raíz de producción con bus en memoria y `Workers()`); `/ready` cableado a la convergencia de tombstones (hoy `TODO` porque `Workers()` está vacío).
- `.github/workflows/`: `ci.yml` (build-test + arch-test, módulos privados por `GH_PAT`, build de `cmd/api` y `cmd/realtime`) y los dos workflows de promoción `d→q` y `q→m`, alineados con los demás servicios Go.
- `tools.go`: fija `arch-test` para `go mod tidy`.

**Archivos modificados:**
- `go.mod`, `go.sum`, `realtime.go`, `ports.go`, `tools.go`, `README.md`
- `internal/{stream,connection,authz,intake,sobre,replay}/`
- `adapters/http/revocacion/revocacion.go`
- `cmd/api/main.go`, `cmd/realtime/main.go`
- `.github/workflows/{ci,promotion-pr-dq,promotion-pr-qm}.yml`

## 2026:10:06 12:55

**Resumen:** Se agregó la plantilla de Pull Request del backend, adaptada al stack Go de AI27.

**Cambios:**
- Se agregó `.github/pull_request_template.md` con secciones de invariantes de arquitectura (I1-I5, contrato primero), base de datos, eventos/bus, verificación (go build/vet/test, arch-test, gofmt), CHANGELOG y checklist de convenciones.

**Archivos modificados:**
- `.github/pull_request_template.md`

## 2026:10:06 12:48

**Resumen:** Se agregó la regla de steering de CHANGELOG y este archivo, antes de que el repo tenga código, para que la convención esté vigente desde el inicio.

**Cambios:**
- Se agregó `.kiro/steering/changelog.md` (`inclusion: always`): toda modificación del repo debe registrarse aquí, en español, con marca de tiempo, resumen, cambios y archivos modificados.
- Se creó `CHANGELOG.md`.

**Archivos modificados:**
- `.kiro/steering/changelog.md`
- `CHANGELOG.md`
