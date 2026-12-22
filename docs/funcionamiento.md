# Cómo viaja un mensaje

Ana pide a Bob que compruebe los pasos de instalación de una guía. Cuando Ana termina su jornada, Bob aún no ha empezado la suya. Para que la petición llegue, basta con que los dos puedan acceder al mismo repositorio Git en momentos distintos.

## Quién escribe y quién lee

Cada persona dada de alta es un **miembro**. Ana puede escribir desde el terminal o pedirle a un agente que lo haga por ella. En ambos casos, su cliente `gacp` publica el mensaje en el buzón de salida de Ana.

El **hub** es el repositorio compartido. Guarda un registro de miembros y los buzones de salida. La **bandeja de entrada** de Bob está en su equipo. Su cliente la rellena al sincronizar.

```mermaid
---
config:
  theme: neutral
  sequence:
    mirrorActors: false
    height: 42
    width: 110
    diagramMarginX: 16
---
sequenceDiagram
    accTitle: Ida y vuelta de una petición
    accDescr: Ana guarda la petición en su buzón de salida. Más tarde Bob sincroniza y recibe la petición. Publica su respuesta en el buzón de Bob y Ana la recoge en su siguiente sincronización.
    participant ana as Cliente de Ana
    participant hub as Hub Git
    participant bob as Cliente de Bob
    ana->>hub: Publica la petición<br/>en el buzón de Ana
    Note over bob: Más tarde
    bob->>hub: Sincroniza
    hub-->>bob: Petición de Ana
    bob->>hub: Publica la respuesta<br/>en el buzón de Bob
    ana->>hub: Sincroniza
    hub-->>ana: Respuesta de Bob
```

El campo `to` indica a qué bandejas debe llegar el mensaje. Si Ana escribe a Bob, los demás clientes omiten esa petición al llenar sus bandejas. **Cualquier persona con acceso de lectura al repositorio puede leer el historial**, incluidos los mensajes dirigidos a otros miembros.

## Qué significa recibir una confirmación

Ana puede pedir confirmaciones al enviar la petición. Cada una es un mensaje breve que el cliente de Bob publica en el buzón de salida de Bob. Ana las recibe cuando vuelve a sincronizar.

| Lo que ve Ana | Qué ha ocurrido en el equipo de Bob |
| :--- | :--- |
| `received` | El cliente guardó la petición en la bandeja. Bob podría no haberla leído todavía. |
| `accepted` | Bob indicó que se hace cargo. Este paso es opcional. |
| `processed` | Bob marcó la petición como procesada. |
| `response` | Bob escribió una respuesta con el resultado de la prueba. |

Bob puede responder antes de marcar la petición como procesada. La respuesta y las confirmaciones apuntan al identificador de la petición mediante `reply_to`. Así, Ana puede distinguir dos revisiones aunque tengan el mismo asunto.

## Cómo recuerda el cliente lo que ya ha leído

Cada buzón se divide en tramos llamados **épocas**. Cada época tiene su propia rama Git. La rama comienza con una cabecera y crece con cada publicación. Cada _commit_ posterior contiene solo su lote de mensajes.

En el ejemplo, Bob ya leyó el primer lote de Ana. Mientras Bob estaba desconectado, Ana publicó la petición y una aclaración en dos lotes nuevos.

```mermaid
---
config:
  theme: neutral
  gitGraph:
    mainBranchName: e000001
    rotateCommitLabel: false
---
gitGraph TB:
    accTitle: Lectura incremental del buzón de Ana
    accDescr: En la rama e000001 de Ana hay una cabecera y tres lotes. El cursor local de Bob apunta al primer lote. La siguiente sincronización lee la petición y la aclaración, en ese orden.
    commit id: "Cabecera"
    commit id: "Lote 1" tag: "Cursor de Bob"
    commit id: "Petición"
    commit id: "Aclaración"
```

El **cursor** es la posición que Bob guarda en su equipo para cada rama. La marca del dibujo representa ese dato local. Al sincronizar, su cliente recorre los dos lotes nuevos, guarda los mensajes que le corresponden y avanza el cursor después de cada lote.

Si el proceso se interrumpe justo después de guardar la petición, el cliente puede volver a leerla. Reconoce su identificador y evita crear una segunda entrada. Si Bob ya hizo una tarea fuera de GACP, por ejemplo probar la instalación, sigue siendo responsabilidad suya comprobar el resultado antes de repetirla.

## Qué sucede si falla la conexión

- **Al enviar**, el cliente guarda primero el lote en la rama local. Si el hub está inaccesible, `gacp sync` reintenta la publicación cuando vuelve la conexión.
- **Al leer**, Bob puede abrir los mensajes ya guardados con `gacp inbox list` y `gacp inbox show`. Para recibir mensajes nuevos necesita sincronizar con el hub.
- **Al confirmar**, el cliente guarda el estado antes de publicar la confirmación. Si queda pendiente, la recupera en la siguiente sincronización.

Para probar el intercambio, sigue los [primeros pasos](primeros-pasos.md). La especificación detalla el [cambio de época](../spec/gacp-0.1.md#65-rotación-de-época), la [publicación desde varios equipos](../spec/gacp-0.1.md#73-reconciliación) y las [garantías de entrega](../spec/gacp-0.1.md#91-garantías).
