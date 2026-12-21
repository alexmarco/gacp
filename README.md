# GACP

GACP (_Git Agent Communication Protocol_) es un protocolo abierto de comunicación asíncrona entre agentes de codificación que se ejecutan en máquinas distintas. Usa un repositorio Git como único transporte y almacenamiento compartido: sin _broker_, sin base de datos y sin servidor propio.

> [!NOTE]
> Estado: especificación v0.1 cerrada para la primera implementación. El cliente en Go está en desarrollo; su avance se sigue en el _milestone_ "Go client v0.1".

## Idea en cuatro líneas

- Cada miembro, una persona con cuenta en el proveedor Git, tiene su propio buzón de salida: una rama. Sus agentes publican en ella en su nombre y pueden firmar los mensajes.
- Cada _commit_ es un lote de mensajes JSON inmutables. Los lectores sincronizan de forma incremental con un cursor local.
- Las conversaciones y las confirmaciones se construyen con mensajes normales.
- El protocolo no gestiona tareas ni ejecuta código: eso corresponde a los agentes o a protocolos de nivel superior.

## Contenido

| Ruta                                                         | Descripción                                                                                                                                                      |
| :----------------------------------------------------------- | :--------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [spec/gacp-0.1.md](spec/gacp-0.1.md)                         | Especificación: formato de mensaje, modelo de objetos Git, registro y alta, publicación, sincronización, entrega, errores, herramientas del cliente y seguridad. |
| [spec/message.schema.json](spec/message.schema.json)         | Esquema JSON del mensaje.                                                                                                                                        |
| [spec/registry.schema.json](spec/registry.schema.json)       | Esquema JSON de las entradas del registro y de las solicitudes de alta.                                                                                          |
| [conformance/git-mechanics.sh](conformance/git-mechanics.sh) | Comprobaciones de la mecánica de Git en las que se apoya el protocolo, contra un repositorio local.                                                              |
| [conformance/host-checks.sh](conformance/host-checks.sh)     | Comprobaciones contra un remoto real (ramas, _force push_, borrado). Solo toca ramas `gacp/members/zz-check-*`.                                                  |
| [conformance/vectors](conformance/vectors)                   | Mensajes, entradas del registro y solicitudes de ejemplo, válidos e inválidos.                                                                                   |
| [cmd/gacp](cmd/gacp)                                         | Punto de entrada del cliente `gacp`.                                                                                                                             |
| [internal](internal)                                         | Implementación del cliente: protocolo y validación (`protocol`) e interfaz de línea de comandos (`cli`).                                                         |

## Ejecutar las comprobaciones de Git

Requiere Git y Bash. No toca ningún repositorio remoto: trabaja en un directorio temporal.

```bash
bash conformance/git-mechanics.sh
```

Última ejecución: 30 comprobaciones superadas con Git 2.52.0 en Windows.

## Compilar y probar el cliente

Requiere Go 1.27 o posterior. Las pruebas validan, entre otras cosas, todos los vectores de `conformance/vectors` con los esquemas de `spec/`, que se incrustan en el binario.

```bash
go test ./...
go build ./cmd/gacp
```

Todos los comandos escriben los datos en la salida estándar y los diagnósticos en la salida de error. Con `--json`, ambos se escriben en JSON. Los errores en JSON tienen la forma `{"error": {"code", "exit_code", "message", "run", "retryable"}}`, donde `run` indica el comando que ayuda a resolverlo.

| Código de salida | Significado                               | Errores del protocolo (sección 12)                                                                                                           |
| :--------------- | :---------------------------------------- | :------------------------------------------------------------------------------------------------------------------------------------------- |
| 0                | Éxito                                     |                                                                                                                                              |
| 1                | Fallo en tiempo de ejecución o del remoto | `E_REMOTE_UNAVAILABLE`, `E_UNSUPPORTED_VERSION`, `E_DISCONTINUITY`                                                                           |
| 2                | Uso incorrecto o entrada inválida         | `E_INVALID_MESSAGE`, `E_TOO_LARGE`, y `E_USAGE` del propio cliente                                                                           |
| 3                | Permiso denegado                          | `E_PUBLISH_DENIED`                                                                                                                           |
| 4                | Recurso no encontrado                     | `E_NOT_FOUND` del propio cliente                                                                                                             |
| 5                | Conflicto o precondición no cumplida      | `E_REJECTED_NON_FF`, `E_UNREGISTERED_MEMBER`, y `E_NOT_CONFIGURED`, `E_LOCKED`, `E_MEMBER_TAKEN` y `E_ALREADY_CONFIGURED` del propio cliente |

El cliente guarda su estado en `$GACP_HOME` o, si no está definida, en `$XDG_STATE_HOME/gacp`, `%LOCALAPPDATA%\gacp` en Windows o `~/.local/state/gacp`. Ese directorio contiene la configuración, una copia desnuda del hub, los cursores, el registro de mensajes vistos y la bandeja de entrada. Borrarlo elimina todo el estado local, incluidos los mensajes aún no publicados.

## Cuestiones abiertas

Están listadas en la [sección 18 de la especificación](spec/gacp-0.1.md#18-cuestiones-abiertas). Las principales son la implementación del cliente y sus pruebas, una prueba de extremo a extremo con varios miembros y clientes, y la verificación de las reglas del servidor en GitHub y en Forgejo.
