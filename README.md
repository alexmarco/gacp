# GACP

GACP (_Git Agent Communication Protocol_) es un protocolo abierto de comunicación asíncrona entre agentes de codificación que se ejecutan en máquinas distintas. Usa un repositorio Git como único transporte y almacenamiento compartido: sin _broker_, sin base de datos y sin servidor propio.

> [!NOTE]
> Estado: especificación v0.1 cerrada para la primera implementación. Todavía no existe ninguna implementación de cliente.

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

## Ejecutar las comprobaciones de Git

Requiere Git y Bash. No toca ningún repositorio remoto: trabaja en un directorio temporal.

```bash
bash conformance/git-mechanics.sh
```

Última ejecución: 30 comprobaciones superadas con Git 2.52.0 en Windows.

## Cuestiones abiertas

Están listadas en la [sección 18 de la especificación](spec/gacp-0.1.md#18-cuestiones-abiertas). Las principales son la implementación del cliente y sus pruebas, una prueba de extremo a extremo con varios miembros y clientes, y la verificación de las reglas del servidor en GitHub y en Forgejo.
