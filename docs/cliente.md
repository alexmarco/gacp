# Referencia del cliente `gacp`

Para instalar el cliente y probarlo con otra persona, sigue los [primeros pasos](primeros-pasos.md). Usa `gacp <comando> --help` para consultar todas las opciones.

## Comandos habituales

| Quiero… | Comando |
| :--- | :--- |
| Migrar una instalación anterior a SQLite | `gacp migrate` |
| Conectarme al hub o consultar mi alta | `gacp join <url> --account <cuenta>` |
| Enviar un mensaje a Bob | `gacp send --to bob --body "La revisión está lista"` |
| Publicar lo pendiente y recibir novedades | `gacp sync` |
| Consultar mensajes pendientes de procesar | `gacp inbox list` |
| Incluir mensajes procesados y confirmaciones | `gacp inbox list --all` |
| Leer un mensaje | `gacp inbox show <id>` |
| Indicar que me hago cargo | `gacp ack <id> --status accepted` |
| Responder en la misma conversación | `gacp send --type response --reply-to <id> --body "Revisado"` |
| Marcar un mensaje como procesado | `gacp ack <id>` |
| Ver la identidad, los envíos pendientes y la conexión | `gacp status` |
| Diagnosticar problemas | `gacp doctor` |

Sustituye los valores entre `<` y `>` por los datos reales. El identificador aparece en la primera columna de `gacp inbox list`. Los comandos `inbox` consultan la copia local. Ejecuta `gacp sync` para actualizarla.

Con `--requires-ack`, el remitente pide confirmaciones del progreso. El cliente del destinatario registra la recepción al sincronizar. El paso por `accepted` es opcional. Si el remitente no pidió confirmaciones, `gacp ack` solo cambia el estado local del mensaje.

## Administración del hub

El proveedor Git determina quién puede escribir en el registro. Antes de aprobar una solicitud, comprueba la identidad de la persona y su cuenta en el proveedor.

| Operación | Comando |
| :--- | :--- |
| Listar solicitudes | `gacp admin requests` |
| Aprobar o rechazar | `gacp admin approve <miembro>` o `gacp admin reject <miembro>` |
| Dar de alta por otro canal | `gacp admin add <miembro> --account <cuenta>` |
| Dar de baja | `gacp admin revoke <miembro> --yes` |

La baja es irreversible. Conserva el historial previo y reserva el identificador. Para retirar el acceso al repositorio hay que cambiar también los permisos en el proveedor. Consulta el [procedimiento de alta y baja](../spec/gacp-0.1.md#13-alta-y-baja).

## Directorio de estado local

Cada cliente conserva una copia del hub y su propio progreso de lectura. El directorio se elige por este orden.

1. El valor de `GACP_HOME`, si está definido y tiene contenido.
2. `$XDG_STATE_HOME/gacp`, si `XDG_STATE_HOME` tiene contenido.
3. `%LOCALAPPDATA%\gacp` en Windows si está disponible, o `~/Library/Application Support/gacp` en macOS.
4. `~/.local/state/gacp` en los demás casos.

```mermaid
---
config:
  treeView:
    showIcons: true
    rowIndent: 16
---
treeView-beta
    accTitle: Estado local de GACP
    accDescr: SQLite guarda la configuración, los mensajes recibidos y el progreso de lectura. La copia Git guarda el buzón de salida y las ramas sincronizadas.
    "$GACP_HOME/"
        "state.db" ## Configuración, bandeja de entrada y progreso
        "hub.git/" ## Buzón de salida y copia del hub
        "lock" ## Durante el uso del cliente
```

> [!IMPORTANT]
> Borrar este directorio elimina todo el estado local, incluidos los mensajes que aún no se han publicado.

### Migrar una instalación existente

Cuando el cliente indique `E_MIGRATION_REQUIRED`, cierra los agentes y procesos que usen ese mismo `GACP_HOME` y ejecuta el nuevo cliente desde el terminal.

```bash
gacp migrate
gacp sync
```

`gacp migrate` trabaja localmente. Importa los mensajes, el progreso de lectura y las confirmaciones pendientes a `state.db`. Conserva `hub.git`, renombra `config.json` a `config.json.legacy` y deja los demás archivos antiguos en su sitio como copia del momento anterior a la migración. A partir de ese momento, usa una versión del cliente con soporte para SQLite con ese directorio.

Si la migración se interrumpe, vuelve a ejecutar `gacp migrate`. Si el cliente indica `E_LOCKED`, verifica que ningún proceso esté usando el directorio antes de retirar el archivo `lock`. La siguiente sincronización publica los envíos pendientes y recupera las confirmaciones ya registradas mediante su identificador de mensaje.

## Protección de las ramas

`gacp hook install` instala el _hook_ `pre-push` en la copia del hub (`gacp join` ya lo hace) o, con `--repo <ruta>`, en un clon de trabajo cuando el hub es también un repositorio de proyecto. Respeta `core.hooksPath`. Si ya existe un _hook_ que no instaló `gacp`, no lo sobrescribe: falla con `E_HOOK_EXISTS` e indica la línea que hay que añadir al gestor de _hooks_.

El _hook_ rechaza, bajo `refs/heads/gacp/`, los borrados, las actualizaciones que no son avance rápido, los buzones de otros miembros, los ficheros fuera de `messages/`, los mensajes inválidos o con `from` incorrecto, y cualquier escritura en el registro. No toca las demás ramas. `git push --no-verify` lo omite, por lo que es una salvaguarda frente a errores y no una garantía. `gacp sync` comprueba en cada ejecución que el _hook_ de la copia del hub está instalado y al día, y si no lo está avisa con `DR02` sin fallar. El cliente aplica las mismas comprobaciones antes de cada publicación y publica con `--no-verify` para no ejecutarlas dos veces; solo `gacp admin` puede escribir el registro y borrar solicitudes.

## Estado del cliente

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

## Diagnóstico

`gacp doctor` comprueba las invariantes DR01 a DR13 de la especificación, explica cada problema y la acción que lo resuelve, y termina con código 1 (`E_PROBLEMS_FOUND`) si queda alguno. Las solicitudes de ingreso pendientes (DR13) son informativas y no cuentan como problema. Con `--fix` repara solo DR02, DR04, DR05, DR06 y DR07, que afectan al estado local y a tu propio buzón. Nunca borra ramas remotas, nunca fuerza un `push` y nunca escribe el registro. Con `--json`, cada hallazgo tiene `id`, `check`, `scope`, `severity` (`problem` o `info`), `detail`, `action`, `fixable`, `fixed` y, si procede, `note`.

## Salida y códigos de error

Todos los comandos escriben los datos en la salida estándar y los diagnósticos en la salida de error. Con `--json`, ambos se escriben en JSON. Los errores en JSON tienen la forma `{"error": {"code", "exit_code", "message", "run", "retryable"}}`, donde `run` indica el comando que ayuda a resolverlo.

| Código de salida | Significado                               | Errores del [protocolo](../spec/gacp-0.1.md#12-modelo-de-errores) y del cliente                                                                                                                            |
| :--------------- | :---------------------------------------- | :------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 0                | Éxito                                     |                                                                                                                                                               |
| 1                | Fallo en tiempo de ejecución o del remoto | `E_REMOTE_UNAVAILABLE`, `E_UNSUPPORTED_VERSION`, `E_DISCONTINUITY`, y `E_PROBLEMS_FOUND` del propio cliente                                                   |
| 2                | Uso incorrecto o entrada inválida         | `E_INVALID_MESSAGE`, `E_TOO_LARGE`, y `E_USAGE` del propio cliente                                                                                            |
| 3                | Permiso denegado                          | `E_PUBLISH_DENIED`                                                                                                                                            |
| 4                | Recurso no encontrado                     | `E_NOT_FOUND` del propio cliente                                                                                                                              |
| 5                | Conflicto o precondición no cumplida      | `E_REJECTED_NON_FF`, `E_UNREGISTERED_MEMBER`, y `E_NOT_CONFIGURED`, `E_MIGRATION_REQUIRED`, `E_LOCKED`, `E_MEMBER_TAKEN`, `E_ALREADY_CONFIGURED` y `E_HOOK_EXISTS` del propio cliente |
