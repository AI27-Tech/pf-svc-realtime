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
`pf-pkg-platform-go` `v0.1.20`. La superficie SSE usada es la de `tracer.9`.

**Plazo de escritura del SSE.** `server.New` fija un `WriteTimeout` de 30 s por
petición, que cortaba todo stream aunque hubiera latidos (DEC-186 #4). Por eso el
sumidero renueva el plazo de escritura de la conexión antes de cada escritura
(delta, latido, `stream.stale`) con `3 × max(timeout de liveness, latido)`
(21 s con los defaults). Si el `ResponseWriter` no soporta el plazo, el handler
responde 502 `roto` al abrir. Ver `adapters/http/stream/stream.go` y `sumidero.go`.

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
`IDENTIDAD_BASE_URL`. Opcionales: `JWT_AUDIENCE`, `JWT_ISSUER`, `HTTP_ADDR`, `SERVICE_NAME`,
`OTEL_EXPORTER_URL`, `HTTPS_ENABLED` y los parámetros de latido, que son
configuración y no constantes del contrato:

| Variable | Default |
| --- | --- |
| `REALTIME_HEARTBEAT` | `4s` |
| `REALTIME_LIVENESS_TIMEOUT` | `7s` |
| `REALTIME_REPLAY_WINDOW` | `2m` |
| `REALTIME_BUS_FRESHNESS` | `15s` |

- `HTTPS_ENABLED` (lo lee `pf-pkg-platform-go/server`): con `true` el proceso sirve
  HTTPS con certificado autofirmado en memoria (TLS 1.2 mínimo); vacío o `false`,
  HTTP. Cualquier otro valor hace fallar el arranque (DEC-186). El ALB termina TLS
  y vuelve a cifrar hacia la tarea; sus health checks no validan el certificado.
- `JWT_ISSUER`: el `iss` que debe traer el token, con el mismo nombre que en `core`
  y `mensajeria`. Con Keycloak es la URL del realm; con Cognito,
  `https://cognito-idp.<región>.amazonaws.com/<pool>`. Sin ella el servicio arranca,
  acepta cualquier emisor y lo avisa una vez en el log; será obligatoria cuando
  infraestructura la agregue en `argos-dev` (E4-T12, DEC-188 #2). Con o sin ella, un
  token con `token_use` distinto de `access` (el ID token de Cognito) se rechaza
  (lo hace `pf-pkg-platform-go/auth` desde `v0.1.20`).
- `REDIS_URL`: `redis://host:puerto/db`, o `rediss://...` si ElastiCache lleva TLS.
- `IDENTIDAD_BASE_URL`: la llamada a `identidad` va por el listener interno `:9443`
  del ALB, con la URL en `https://` (DEC-186). Es la única llamada saliente a otro
  servicio.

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
go run github.com/AI27-Tech/pf-pkg-platform-go/tools/arch-test@v0.1.19 .
```

El CI (`.github/workflows/ci.yml`) corre `build`, `vet`, `test`, el build de
`cmd/api` y `cmd/realtime`, y `arch-test` en los PR hacia `pf-rt-d`, `pf-rt-q` y
`pf-rt-m`. Todo cambio se registra en `CHANGELOG.md` (`.kiro/steering/changelog.md`).
