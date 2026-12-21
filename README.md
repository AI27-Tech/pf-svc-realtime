# pf-svc-realtime

Servicio `realtime` de AI27: mantiene las conexiones SSE abiertas y **entrega
sobres ya autorizados** por ellas —con secuencia de transporte, prioridad, TTL,
deduplicación y latido— **sin saber qué significa el contenido**. Es el *cómo*
de la separación cuándo/qué/cómo (ADR 28); el *cuándo* y el *qué* los decide
`mensajeria`.

Tercer deployable obligatorio de V1 junto a `core` y `mensajeria` (ADR 29).

Autoridad de diseño: `docs/arquitectura/services/realtime.md` y ADR 26, 28, 29.
No reabrir decisiones cerradas ahí.

## Estado

**Scaffold con el handler SSE montado (E0-T9).** `GET /api/v1/stream` abre la
línea, la autoriza con el token, la mantiene viva con latido y responde
`409 stream_resync_required` si llega `Last-Event-ID` (en V1 no hay registro
durable de líneas). Todavía **no entrega deltas de dominio**: `Workers()`
devuelve vacío y el consumidor del tema restringido, el difusor de
`sesion.revocada` y el cargador del snapshot de tombstones están como `TODO`
(DEC-090). Lo que sigue fuera del contrato congelado (codificación del
`id`/`Last-Event-ID`, eventos de control de línea como `stream.stale`, registro
versionado de tipos de `mensajeria`, emergencia) espera una ola contractual
futura.

Versiones fijadas en `go.mod`: contratos `v0.1.0-tracer.21` y
`pf-pkg-platform-go` `v0.1.9`. La superficie SSE usada es la de `tracer.9`.

## Forma del módulo

- `realtime.go` — `New`, `Routes`, `Workers`. Sin `Consultas()`: ningún módulo
  llama a `realtime` en proceso. `Pools` lleva solo Redis (sin Postgres,
  realtime.md (e)). `Routes` monta `GET /api/v1/stream` detrás de
  `auth.Middleware` y **no monta nada si no hay `Autenticador`** (standalone).
- `ports.go` — `RevocacionPort`: la única arista síncrona saliente, hacia
  `identidad`, siempre HTTP (DEC-051).
- `internal/stream` — línea resumible: `StreamID`, `Epoch`, `TransportSeq` (tipos
  de transporte, nunca mezclados con un cursor de dominio) y validación de
  `Last-Event-ID`.
- `internal/connection` — una gorutina por conexión; `select` de cuatro ramas
  (cierre del cliente, desalojo, latido, delta) sobre `net/http`, sin framework.
- `internal/authz` — verificación JWT local, proyección de tombstones e
  invalidaciones, desalojo (ADR 26/28).
- `internal/intake` — consumo de la suscripción durable del tema restringido;
  valida tipo/versión, cuarentena antes del fanout (ADR 29).
- `internal/sobre`, `internal/replay` — prioridad/TTL/dedup declarados y ventana
  de replay corta en Redis.
- `adapters/http/stream` — handler SSE de `GET /api/v1/stream` y el sumidero que
  escribe los frames (`id`/`data`, latido como comentario, `stream.stale`).
- `adapters/http/revocacion` — adaptador del `RevocacionPort` sobre el cliente
  generado de `identidad`.
- `cmd/api` — arranque standalone (I5): `/health`, `/ready`; sin Redis,
  autenticador ni bus, así que no monta el stream.
- `cmd/realtime` — raíz de producción: Redis, verificador JWT contra el JWKS,
  adaptador de revocación hacia `identidad`, bus y `Workers()` embebidos. El
  bus sigue siendo el **bus en memoria** de `pf-pkg-platform-go`; el broker real
  no está cableado aquí todavía.

## Configuración (`cmd/realtime`)

Requeridas (el arranque falla sin ellas): `REDIS_URL`, `JWKS_URL`,
`IDENTIDAD_BASE_URL`. Opcionales: `JWT_AUDIENCE`, `HTTP_ADDR`, `SERVICE_NAME`,
`OTEL_EXPORTER_URL` y los parámetros de latido, que son configuración y no
constantes del contrato:

| Variable | Default |
| --- | --- |
| `REALTIME_HEARTBEAT` | `4s` |
| `REALTIME_LIVENESS_TIMEOUT` | `7s` |
| `REALTIME_REPLAY_WINDOW` | `2m` |
| `REALTIME_BUS_FRESHNESS` | `15s` |

`cmd/api` solo lee `HTTP_ADDR`, `SERVICE_NAME` y `OTEL_EXPORTER_URL`.

## Convención de idioma

Prosa y comentarios en español (México); identificadores en inglés salvo los
sustantivos de dominio (`sobre`, `sesion`, `viaje`, `Audiencia`), que conservan
su forma canónica en español. Ver `argos-context/naming-conventions.md` del workspace de producto `ai-27`.

## Verificación

```sh
go build ./...
go vet ./...
go test ./...
go build ./cmd/api ./cmd/realtime
go run github.com/AI27-Tech/pf-pkg-platform-go/tools/arch-test@v0.1.7 .
```

El CI (`.github/workflows/ci.yml`) corre `build`, `vet`, `test`, el build de
`cmd/api` y `cmd/realtime`, y `arch-test` en los PR hacia `pf-rt-d`, `pf-rt-q` y
`pf-rt-m`. Todo cambio se registra en `CHANGELOG.md` (`.kiro/steering/changelog.md`).
