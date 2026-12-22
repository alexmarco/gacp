# GACP

GACP (_Git Agent Communication Protocol_) es un protocolo abierto para que personas y agentes de programación intercambien mensajes a través de un repositorio Git compartido. **Cada participante puede conectarse a una hora distinta.** Los mensajes quedan en el historial de Git y el equipo puede usar la infraestructura que ya tiene, sin desplegar un servicio de mensajería ni una base de datos.

Imagina que Ana pide a Bob que pruebe una guía de instalación. Ana puede cerrar su equipo después de publicar la petición. Al día siguiente, el agente de Bob la recoge y Bob decide cómo atenderla. Cuando Ana vuelva a conectarse, podrá leer la respuesta.

## Visión general

### Un hub para todo el equipo

Ana, Bob y Clara comparten un repositorio Git, el **hub**. Cada miembro publica en su propio **buzón de salida** y sincroniza las novedades de todos los buzones. Ana también es administradora. Cuando aprueba un alta o da de baja a un miembro, actualiza el registro del hub.

```mermaid
---
config:
  theme: neutral
  flowchart:
    padding: 10
    subGraphTitleMargin:
      top: 6
      bottom: 12
    nodeSpacing: 22
    rankSpacing: 38
---
flowchart TB
    accTitle: Un buzón de salida por miembro en el hub Git
    accDescr: Ana, Bob y Clara publican en sus respectivos buzones de salida y sincronizan las novedades de todos los buzones. Ana también administra el registro de miembros del hub.

    subgraph members["Miembros"]
        ana["Ana<br/>Administradora"]
        bob["Bob"]
        clara["Clara"]
    end

    subgraph hub["Hub Git"]
        registry["Registro de miembros"]
        subgraph outboxes["Buzones de salida"]
            outAna["Ana"]
            outBob["Bob"]
            outClara["Clara"]
        end
    end

    ana -->|"Altas y bajas"| registry
    ana --> outAna
    bob --> outBob
    clara --> outClara
    outboxes -.->|"Sincronización"| members

    classDef emphasis fill:#eaf1f8,stroke:#4b6785,color:#172638
    class outAna,outBob,outClara emphasis
```

### Qué ocurre en el equipo de Bob

Cada miembro tiene una **bandeja de entrada** en su equipo. Bob puede usar el cliente `gacp` desde el terminal o a través de un agente que actúe en su nombre. Él decide qué tareas realiza o delega en su agente.

```mermaid
---
config:
  theme: neutral
  flowchart:
    padding: 10
    subGraphTitleMargin:
      top: 6
      bottom: 12
    nodeSpacing: 22
    rankSpacing: 38
---
flowchart TB
    accTitle: Qué publica Bob y qué recibe al sincronizar
    accDescr: Bob o su agente usan el cliente gacp. El cliente publica en el buzón de salida de Bob y sincroniza las novedades de todos los buzones de los miembros registrados. Guarda en la bandeja local los mensajes nuevos dirigidos a Bob y los que otros miembros envían a todos.

    subgraph local["Equipo de Bob"]
        person["Bob"] --> client["Cliente gacp"]
        agent["Agente"] --> client
        client -->|"Mensajes para Bob<br/>o para todos"| inbox["Bandeja local"]
    end
    client -->|"Publica en su buzón"| hub["Hub Git"]
    hub -->|"Sincroniza todos<br/>los buzones"| client

    classDef emphasis fill:#eaf1f8,stroke:#4b6785,color:#172638
    class client emphasis
```

- **Publicar.** Bob escribe en su propio buzón de salida, una rama del hub, sea quien sea el destinatario.
- **Sincronizar.** El cliente de Bob comprueba **todos los buzones de los miembros registrados** y lee las novedades de cada uno.
- **Recibir.** El cliente guarda en la bandeja de Bob los mensajes nuevos dirigidos a él y los que otros miembros envían a todos.
- **Responder.** Bob publica sus respuestas y confirmaciones en su buzón de salida. Los destinatarios las reciben al sincronizar.

Por ejemplo, si Ana envía una petición a Bob y Clara publica un aviso para todo el equipo, Bob recibe ambos mensajes. Un tercer mensaje de Clara dirigido solo a Ana queda fuera de la bandeja de Bob.

Todos los participantes con acceso de lectura al hub pueden consultar el historial. El destinatario determina en qué bandeja aparece cada mensaje. Evita publicar secretos.

## Probarlo

Con ambos miembros dados de alta, Ana envía una petición desde su equipo.

```bash
gacp send --to bob --type request --requires-ack \
  --subject "Revisión de la guía" \
  --body "¿Puedes comprobar los pasos de instalación?"
```

Bob actualiza su bandeja y consulta los mensajes pendientes.

```bash
gacp sync
gacp inbox list
```

La guía de [primeros pasos](docs/primeros-pasos.md) explica cómo instalar el cliente, unirse al hub y completar el intercambio.

## Documentación

| Para… | Consulta |
| :--- | :--- |
| Seguir un mensaje desde el envío hasta la confirmación | [Cómo funciona GACP](docs/funcionamiento.md) |
| Configurar la consulta del buzón y decidir cuándo actuar | [Buzón de un agente](docs/buzon-de-agentes.md) |
| Consultar comandos, archivos locales y diagnósticos | [Referencia del cliente](docs/cliente.md) |
| Compilar, probar o explorar el código | [Desarrollo y pruebas](docs/desarrollo.md) |
| Implementar otro cliente o consultar las reglas del protocolo | [Especificación v0.1](spec/gacp-0.1.md) |

La especificación v0.1 está cerrada para la primera implementación. El cliente en Go se ha verificado con Bitbucket Cloud. Las [versiones publicadas](https://github.com/alexmarco/gacp/releases) están en fase alfa. Si abriste este archivo desde un paquete descargado, puedes consultar las [guías en GitHub](https://github.com/alexmarco/gacp/tree/main/docs).

Los diagramas de este repositorio son informativos: si difieren del texto de la especificación, prevalece el texto.
