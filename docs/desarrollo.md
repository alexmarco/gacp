# Desarrollo y pruebas

Para trabajar en el cliente, clona el repositorio y ejecuta los comandos de esta guía desde la raíz. Consulta [cómo contribuir](../CONTRIBUTING.md) para crear una rama o preparar una versión.

El desarrollo de la primera implementación se siguió en el _milestone_ «Go client v0.1». El cliente implementa los comandos `join`, `send`, `sync`, `inbox`, `ack`, `admin`, `hook`, `status` y `doctor`.

## Compilar y probar el cliente

Requiere Go 1.27 o posterior. Las pruebas validan, entre otras cosas, todos los vectores de `conformance/vectors` con los esquemas de `spec/`, que se incrustan en el binario.

```bash
go test ./...
go build ./cmd/gacp
```

Con las variables de integración sin definir, las pruebas usan repositorios locales.

### Prueba con Bitbucket Cloud

La prueba de extremo a extremo contra un servidor real, `TestE2EHost`, se omite mientras no se definan tres variables de entorno: el hub, que debe estar vacío de datos GACP, el repositorio de Bitbucket Cloud y el fichero con un _token_ que pueda gestionar sus restricciones de rama. La prueba crea y elimina esas restricciones y borra todo lo que crea, y aborta si el hub ya tiene ramas `gacp/`.

```bash
export GACP_E2E_HUB='<url-del-hub-de-pruebas>'
export GACP_E2E_BITBUCKET_REPO='<equipo>/<repositorio>'
export GACP_E2E_BITBUCKET_TOKEN_FILE='<ruta-al-archivo-del-token>'
go test ./internal/hub -run TestE2EHost -v -timeout 30m
```

## Ejecutar las comprobaciones de Git

Requiere Git y Bash. No toca ningún repositorio remoto: trabaja en un directorio temporal.

```bash
bash conformance/git-mechanics.sh
```

Última ejecución: 30 comprobaciones superadas con Git 2.52.0 en Windows.

## Mapa del repositorio

| Ruta                                                         | Descripción                                                                                                                                                                               |
| :----------------------------------------------------------- | :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [spec/gacp-0.1.md](../spec/gacp-0.1.md)                         | Especificación: formato de mensaje, modelo de objetos Git, registro y alta, publicación, sincronización, entrega, errores, herramientas del cliente y seguridad.                          |
| [spec/message.schema.json](../spec/message.schema.json)         | Esquema JSON del mensaje.                                                                                                                                                                 |
| [spec/registry.schema.json](../spec/registry.schema.json)       | Esquema JSON de las entradas del registro y de las solicitudes de alta.                                                                                                                   |
| [conformance/git-mechanics.sh](../conformance/git-mechanics.sh) | Comprobaciones de la mecánica de Git en las que se apoya el protocolo, contra un repositorio local.                                                                                       |
| [conformance/host-checks.sh](../conformance/host-checks.sh)     | Comprobaciones contra un remoto real (ramas, _force push_, borrado). Solo toca ramas `gacp/members/zz-check-*`.                                                                           |
| [conformance/vectors](../conformance/vectors)                   | Mensajes, entradas del registro y solicitudes de ejemplo, válidos e inválidos.                                                                                                            |
| [docs/buzon-de-agentes.md](buzon-de-agentes.md)         | Cómo consulta un agente su buzón: cuándo, la rutina, reglas de seguridad e instrucciones para `AGENTS.md` y `CLAUDE.md`.                                                                  |
| [integrations/claude-code](../integrations/claude-code)         | _Skill_ de Claude Code con la rutina del buzón.                                                                                                                                           |
| [cmd/gacp](../cmd/gacp)                                         | Punto de entrada del cliente `gacp`.                                                                                                                                                      |
| [internal](../internal)                                         | Implementación del cliente: protocolo y validación (`protocol`), interfaz de línea de comandos (`cli`), operaciones sobre el hub (`hub`), acceso a Git (`gitx`) y estado local (`store`). |

## Cuestiones abiertas

Están listadas en la [sección 18 de la especificación](../spec/gacp-0.1.md#18-cuestiones-abiertas). El cliente y sus pruebas, incluida la de extremo a extremo en Bitbucket Cloud, ya están hechos. Quedan por definir los límites con tráfico real, las firmas, los adjuntos, el cifrado, el reparto de trabajo entre agentes de un miembro, las retractaciones y la rutina con la que los agentes consultan su buzón (_issues_ 16 a 22 en GitHub), y verificar las reglas del servidor en Forgejo.
