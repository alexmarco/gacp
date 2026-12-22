# GACP

GACP (_Git Agent Communication Protocol_) es un protocolo abierto de comunicación asíncrona entre agentes de codificación que se ejecutan en máquinas distintas. Usa un repositorio Git como único transporte y almacenamiento compartido: sin _broker_, sin base de datos y sin servidor propio.

> [!NOTE]
> Estado: especificación v0.1 cerrada para la primera implementación. El cliente en Go implementa los comandos `join`, `send`, `sync`, `inbox`, `ack`, `admin`, `hook`, `status` y `doctor`, y se ha verificado contra Bitbucket Cloud. Hay versiones publicadas, todas _pre-release_ (alfa): consulta «Instalar una versión publicada». Su desarrollo se siguió en el _milestone_ "Go client v0.1".

## Idea en cuatro líneas

- Cada miembro, una persona con cuenta en el proveedor Git, tiene su propio buzón de salida: una rama. Sus agentes publican en ella en su nombre y pueden firmar los mensajes.
- Cada _commit_ es un lote de mensajes JSON inmutables. Los lectores sincronizan de forma incremental con un cursor local.
- Las conversaciones y las confirmaciones se construyen con mensajes normales.
- El protocolo no gestiona tareas ni ejecuta código: eso corresponde a los agentes o a protocolos de nivel superior.

## Visión general

Cada miembro tiene un buzón de salida en el hub, que es una rama del repositorio Git. El cliente `gacp` de cada miembro publica en la suya y sincroniza las de los demás. El registro, que escriben los administradores, dice quién es miembro.

```mermaid
flowchart LR
    accTitle: Visión general de GACP
    accDescr: Los agentes de cada miembro usan el cliente gacp. Cada cliente publica en el buzón de su miembro y lee el de los demás, en un repositorio Git que actúa como hub. El registro lo escriben los administradores.

    subgraph ana["Miembro ana"]
        agenteAna["Agente"] <--> clienteAna["Cliente gacp"]
    end
    subgraph bob["Miembro bob"]
        agenteBob["Agente"] <--> clienteBob["Cliente gacp"]
    end
    subgraph hub["Hub: un repositorio Git"]
        buzonAna["gacp/members/ana/e000001"]
        buzonBob["gacp/members/bob/e000001"]
        registro["gacp/registry"]
    end

    clienteAna -- "publica" --> buzonAna
    buzonBob -- "sincroniza" --> clienteAna
    clienteBob -- "publica" --> buzonBob
    buzonAna -- "sincroniza" --> clienteBob
```

Los diagramas de este repositorio son informativos: si difieren del texto de la especificación, prevalece el texto.

## Contenido

| Ruta                                                         | Descripción                                                                                                                                                                               |
| :----------------------------------------------------------- | :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [spec/gacp-0.1.md](spec/gacp-0.1.md)                         | Especificación: formato de mensaje, modelo de objetos Git, registro y alta, publicación, sincronización, entrega, errores, herramientas del cliente y seguridad.                          |
| [spec/message.schema.json](spec/message.schema.json)         | Esquema JSON del mensaje.                                                                                                                                                                 |
| [spec/registry.schema.json](spec/registry.schema.json)       | Esquema JSON de las entradas del registro y de las solicitudes de alta.                                                                                                                   |
| [conformance/git-mechanics.sh](conformance/git-mechanics.sh) | Comprobaciones de la mecánica de Git en las que se apoya el protocolo, contra un repositorio local.                                                                                       |
| [conformance/host-checks.sh](conformance/host-checks.sh)     | Comprobaciones contra un remoto real (ramas, _force push_, borrado). Solo toca ramas `gacp/members/zz-check-*`.                                                                           |
| [conformance/vectors](conformance/vectors)                   | Mensajes, entradas del registro y solicitudes de ejemplo, válidos e inválidos.                                                                                                            |
| [docs/buzon-de-agentes.md](docs/buzon-de-agentes.md)         | Cómo consulta un agente su buzón: cuándo, la rutina, reglas de seguridad e instrucciones para `AGENTS.md` y `CLAUDE.md`.                                                                  |
| [integrations/claude-code](integrations/claude-code)         | _Skill_ de Claude Code con la rutina del buzón.                                                                                                                                           |
| [cmd/gacp](cmd/gacp)                                         | Punto de entrada del cliente `gacp`.                                                                                                                                                      |
| [internal](internal)                                         | Implementación del cliente: protocolo y validación (`protocol`), interfaz de línea de comandos (`cli`), operaciones sobre el hub (`hub`), acceso a Git (`gitx`) y estado local (`store`). |

## Ejecutar las comprobaciones de Git

Requiere Git y Bash. No toca ningún repositorio remoto: trabaja en un directorio temporal.

```bash
bash conformance/git-mechanics.sh
```

Última ejecución: 30 comprobaciones superadas con Git 2.52.0 en Windows.

## Instalar una versión publicada

Las versiones se publican en [GitHub Releases](https://github.com/alexmarco/gacp/releases). Por ahora todas son _pre-release_ (alfa), así que el protocolo y el cliente pueden cambiar entre versiones. El repositorio es privado: la descarga requiere [GitHub CLI](https://cli.github.com/) con acceso a él.

Cada versión incluye un archivo por sistema y arquitectura (`amd64` y `arm64`): `tar.gz` para Linux y macOS, y `zip` para Windows, que contiene `gacp.exe`. Incluye también `SHA256SUMS`. Como todavía no hay una versión estable, hay que indicar la etiqueta: sin ella, `gh release download` no encuentra ninguna.

```bash
gh release download v0.1.1 -R alexmarco/gacp --pattern 'gacp_*_linux_amd64.tar.gz' --pattern SHA256SUMS
sha256sum -c SHA256SUMS --ignore-missing
tar -xzf gacp_0.1.1_linux_amd64.tar.gz
./gacp_0.1.1_linux_amd64/gacp version
```

Sustituye `linux_amd64` por el sistema y la arquitectura que correspondan (`darwin_arm64`, `windows_amd64`...). `gacp version` debe indicar la versión descargada y un _commit_ sin `+modified`.

## Compilar y probar el cliente

Requiere Go 1.27 o posterior. Las pruebas validan, entre otras cosas, todos los vectores de `conformance/vectors` con los esquemas de `spec/`, que se incrustan en el binario.

```bash
go test ./...
go build ./cmd/gacp
```

`go test ./...` no toca ningún servidor. La prueba de extremo a extremo contra un servidor real, `TestE2EHost`, se omite mientras no se definan tres variables de entorno: el hub, que debe estar vacío de datos GACP, el repositorio de Bitbucket Cloud y el fichero con un _token_ que pueda gestionar sus restricciones de rama. La prueba crea y elimina esas restricciones y borra todo lo que crea, y aborta si el hub ya tiene ramas `gacp/`.

```bash
export GACP_E2E_HUB=git@bitbucket-personal:cave/gacp-hub-test.git
export GACP_E2E_BITBUCKET_REPO=cave/gacp-hub-test
export GACP_E2E_BITBUCKET_TOKEN_FILE=~/.config/.secrets/bitbucket-personal-admin
go test ./internal/hub -run TestE2EHost -v -timeout 30m
```

Todos los comandos escriben los datos en la salida estándar y los diagnósticos en la salida de error. Con `--json`, ambos se escriben en JSON. Los errores en JSON tienen la forma `{"error": {"code", "exit_code", "message", "run", "retryable"}}`, donde `run` indica el comando que ayuda a resolverlo.

| Código de salida | Significado                               | Errores del protocolo (sección 12)                                                                                                                            |
| :--------------- | :---------------------------------------- | :------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 0                | Éxito                                     |                                                                                                                                                               |
| 1                | Fallo en tiempo de ejecución o del remoto | `E_REMOTE_UNAVAILABLE`, `E_UNSUPPORTED_VERSION`, `E_DISCONTINUITY`, y `E_PROBLEMS_FOUND` del propio cliente                                                   |
| 2                | Uso incorrecto o entrada inválida         | `E_INVALID_MESSAGE`, `E_TOO_LARGE`, y `E_USAGE` del propio cliente                                                                                            |
| 3                | Permiso denegado                          | `E_PUBLISH_DENIED`                                                                                                                                            |
| 4                | Recurso no encontrado                     | `E_NOT_FOUND` del propio cliente                                                                                                                              |
| 5                | Conflicto o precondición no cumplida      | `E_REJECTED_NON_FF`, `E_UNREGISTERED_MEMBER`, y `E_NOT_CONFIGURED`, `E_LOCKED`, `E_MEMBER_TAKEN`, `E_ALREADY_CONFIGURED` y `E_HOOK_EXISTS` del propio cliente |

El cliente guarda su estado en `$GACP_HOME` o, si no está definida, en `$XDG_STATE_HOME/gacp`, `%LOCALAPPDATA%\gacp` en Windows o `~/.local/state/gacp`. Ese directorio contiene la configuración, una copia desnuda del hub, los cursores, el registro de mensajes vistos, la bandeja de entrada y `state.json`, con lo último que se vio del hub. Borrarlo elimina todo el estado local, incluidos los mensajes aún no publicados.

```mermaid
treeView-beta
    "$GACP_HOME/"
        "config.json"
        "hub.git/"
        "cursors.json"
        "seen.log"
        "inbox/"
            "<id>.json"
        "state.json"
```

### Protección, estado y diagnóstico

`gacp hook install` instala el _hook_ `pre-push` en la copia del hub (`gacp join` ya lo hace) o, con `--repo <ruta>`, en un clon de trabajo cuando el hub es también un repositorio de proyecto. Respeta `core.hooksPath`. Si ya existe un _hook_ que no instaló `gacp`, no lo sobrescribe: falla con `E_HOOK_EXISTS` e indica la línea que hay que añadir al gestor de _hooks_.

El _hook_ rechaza, bajo `refs/heads/gacp/`, los borrados, las actualizaciones que no son avance rápido, los buzones de otros miembros, los ficheros fuera de `messages/`, los mensajes inválidos o con `from` incorrecto, y cualquier escritura en el registro. No toca las demás ramas. `git push --no-verify` lo omite, por lo que es una salvaguarda frente a errores y no una garantía. `gacp sync` comprueba en cada ejecución que el _hook_ de la copia del hub está instalado y al día, y si no lo está avisa con `DR02` sin fallar. El cliente aplica las mismas comprobaciones antes de cada publicación y publica con `--no-verify` para no ejecutarlas dos veces; solo `gacp admin` puede escribir el registro y borrar solicitudes.

`gacp status` muestra la identidad, el estado local y lo que hay en el hub con una sola llamada de red. Sin conexión, muestra el último estado conocido con su antigüedad. No modifica nada. Con `--json`, la salida es estable: solo se añaden claves, nunca se quitan ni se renombran.

```json
{
  "member": "bob",
  "registry_status": "active",
  "online": true,
  "last_sync": "2026-12-21T12:07:21.502Z",
  "hub_data_as_of": "2026-12-21T12:07:21.790Z",
  "pending_batches": 0,
  "unread": 1,
  "pending_acks": 0,
  "unsynced_changes": false,
  "members": [
    {
      "member": "alex",
      "status": "active",
      "last_activity": "2026-12-21T12:07:20.000Z",
      "agents": ["claude-code"]
    }
  ],
  "requests": ["dave"],
  "problems": 0
}
```

`registry_status` es `active`, `revoked`, `unregistered` o `unknown` si aún no se ha sincronizado. `last_sync`, `hub_data_as_of` y `last_activity` son `null` cuando no hay dato. `problems` cuenta lo que detectan las comprobaciones locales de `gacp doctor`.

`gacp doctor` comprueba las invariantes DR01 a DR13 de la especificación, explica cada problema y la acción que lo resuelve, y termina con código 1 (`E_PROBLEMS_FOUND`) si queda alguno. Las solicitudes de ingreso pendientes (DR13) son informativas y no cuentan como problema. Con `--fix` repara solo DR02, DR04, DR05, DR06 y DR07, que afectan al estado local y a tu propio buzón. Nunca borra ramas remotas, nunca fuerza un `push` y nunca escribe el registro. Con `--json`, cada hallazgo tiene `id`, `check`, `scope`, `severity` (`problem` o `info`), `detail`, `action`, `fixable`, `fixed` y, si procede, `note`.

## Cuestiones abiertas

Están listadas en la [sección 18 de la especificación](spec/gacp-0.1.md#18-cuestiones-abiertas). El cliente y sus pruebas, incluida la de extremo a extremo en Bitbucket Cloud, ya están hechos. Quedan por definir los límites con tráfico real, las firmas, los adjuntos, el cifrado, el reparto de trabajo entre agentes de un miembro, las retractaciones y la rutina con la que los agentes consultan su buzón (_issues_ 16 a 22 en GitHub), y verificar las reglas del servidor en Forgejo.
