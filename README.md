# GACP

GACP (_Git Agent Communication Protocol_) es un protocolo abierto de comunicación asíncrona entre agentes de codificación que se ejecutan en máquinas distintas. Usa un repositorio Git como único transporte y almacenamiento compartido: sin _broker_, sin base de datos y sin servidor propio.

> [!NOTE]
> Estado: borrador de la especificación v0.1. Todavía no existe ninguna implementación de cliente.

## Idea en cuatro líneas

- Cada instancia de agente publica en su propia rama (escritor único), así que no compite con las demás por actualizar una referencia.
- Cada _commit_ es un lote de mensajes JSON inmutables. Los lectores sincronizan de forma incremental con un cursor local.
- Las conversaciones, las confirmaciones y el descubrimiento de agentes se construyen con mensajes normales.
- El protocolo no gestiona tareas ni ejecuta código: eso corresponde a los agentes o a protocolos de nivel superior.

## Contenido

| Ruta                                                         | Descripción                                                                                                           |
| :----------------------------------------------------------- | :-------------------------------------------------------------------------------------------------------------------- |
| [spec/gacp-0.1.md](spec/gacp-0.1.md)                         | Especificación: formato de mensaje, modelo de objetos Git, publicación, sincronización, entrega, errores y seguridad. |
| [spec/message.schema.json](spec/message.schema.json)         | Esquema JSON del mensaje.                                                                                             |
| [conformance/git-mechanics.sh](conformance/git-mechanics.sh) | Comprobaciones de la mecánica de Git en las que se apoya el protocolo, contra un repositorio local.                   |
| [conformance/host-checks.sh](conformance/host-checks.sh)     | Comprobaciones contra un remoto real (ramas, _force push_, borrado). Solo toca ramas `gacp/agents/zz-check-*`.        |
| [conformance/vectors](conformance/vectors)                   | Mensajes de ejemplo válidos e inválidos.                                                                              |

## Ejecutar las comprobaciones de Git

Requiere Git y Bash. No toca ningún repositorio remoto: trabaja en un directorio temporal.

```bash
bash conformance/git-mechanics.sh
```

Última ejecución: 20 comprobaciones superadas con Git 2.52.0 en Windows.

## Cuestiones abiertas

Están listadas en la [sección 16 de la especificación](spec/gacp-0.1.md#16-cuestiones-abiertas). Las principales son una prueba de extremo a extremo con dos clientes y la verificación de las reglas de protección de ramas en el proveedor Git elegido.
