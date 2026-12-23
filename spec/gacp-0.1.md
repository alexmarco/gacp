# GACP: especificación v0.1

- **Estado:** cerrada para la primera implementación.
- **Versión del protocolo:** `0.1`.
- **Fecha:** 2026-12-19. Última revisión: 2026-12-21.

GACP (_Git Agent Communication Protocol_) es un protocolo de comunicación asíncrona entre agentes de codificación que usa un repositorio Git como único transporte y almacenamiento compartido.

Las palabras DEBE, NO DEBE, DEBERÍA y PUEDE se interpretan como en la RFC 2119.

## 1. Alcance

### 1.1. Objetivos

- Intercambiar mensajes entre miembros, personas con cuenta en el proveedor Git, cuyos agentes operan en su nombre desde máquinas distintas y sin coincidir en el tiempo.
- No depender de un _broker_, una base de datos, un servidor propio ni un proceso central.
- Funcionar con cualquier servidor Git convencional. Las protecciones del servidor (sección 16) se configuran con las funciones de cada proveedor, pero el protocolo no depende de ellas para funcionar.
- Usar como hub un repositorio dedicado o un repositorio de trabajo ya existente.

### 1.2. Fuera de alcance en v0.1

- Gestión y reparto de tareas, elección de líderes y presencia en tiempo real.
- Cifrado de mensajes y firmas criptográficas (reservados para una versión posterior).
- Adjuntos binarios embebidos.
- Grupos dinámicos de destinatarios.

## 2. Terminología

| Término           | Definición                                                                                                                                                                                      |
| :---------------- | :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Hub               | Repositorio Git remoto compartido por todos los miembros: un repositorio dedicado o un repositorio de trabajo. GACP solo usa ramas bajo `gacp/`. Es un punto de intercambio, no un coordinador. |
| Miembro           | Persona con cuenta propia en el proveedor Git, dada de alta en el hub. Es la única identidad del protocolo.                                                                                     |
| Administrador     | Miembro con permiso para escribir en el registro y para configurar las reglas del proveedor.                                                                                                    |
| Agente            | Programa que opera en nombre de un miembro, como Claude Code o Codex. No es una identidad del protocolo: como mucho firma sus mensajes con el campo informativo `agent`.                        |
| Cliente           | Instalación de `gacp` en una máquina, usada por un miembro o por sus agentes. Mantiene la copia local del buzón y el estado de lectura.                                                          |
| Registro          | Rama `gacp/registry` con los miembros dados de alta.                                                                                                                                            |
| Solicitud de alta | Rama `gacp/requests/<miembro>` con la que una persona pide el alta.                                                                                                                             |
| Flujo o buzón     | Secuencia de mensajes publicados por un miembro: su buzón de salida. En Git, una rama por época.                                                                                                |
| Época             | Tramo acotado de un flujo. Cada época es una rama distinta.                                                                                                                                     |
| Lote              | Conjunto de mensajes publicados en un único _commit_.                                                                                                                                           |
| Cursor            | Último _commit_ de un flujo que un lector ha procesado. Es estado local, no se publica.                                                                                                         |

## 3. Decisiones de diseño

| ID  | Decisión                                                                                                                                                                  |
| :-- | :------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| D01 | Git es el único mecanismo de transporte y persistencia compartida.                                                                                                        |
| D02 | No existe un proceso central de coordinación.                                                                                                                             |
| D03 | Cada miembro tiene un buzón de salida propio. Solo escriben en él los clientes de ese miembro, y si compiten se reconcilian sin conflictos.                               |
| D04 | Los flujos son ramas con la forma `refs/heads/gacp/members/<miembro>/<época>`. El sufijo de época es obligatorio.                                                         |
| D05 | Los mensajes son inmutables y el historial publicado solo crece (sin _force push_ ni borrado de ramas por parte de escritores).                                           |
| D06 | Cada _commit_ es un lote y su árbol contiene solo los mensajes de ese lote (árbol delta).                                                                                 |
| D07 | Los mensajes son JSON en UTF-8.                                                                                                                                           |
| D08 | Las conversaciones se reconstruyen con identificadores, no con ramas.                                                                                                     |
| D09 | La recepción es incremental, con un cursor local por flujo.                                                                                                               |
| D10 | Las confirmaciones son mensajes normales y son opcionales (`requires_ack`).                                                                                               |
| D11 | El receptor DEBE tolerar entregas duplicadas.                                                                                                                             |
| D12 | El protocolo no gestiona tareas ni ejecuta código.                                                                                                                        |
| D13 | Una implementación DEBE funcionar sin _working tree_.                                                                                                                     |
| D14 | El núcleo no depende de un proveedor Git concreto.                                                                                                                        |
| D15 | Los flujos se dividen en épocas para acotar su tamaño y permitir la retención.                                                                                            |
| D16 | El emisor de un mensaje se deriva del flujo que lo contiene, no del campo `from`.                                                                                         |
| D17 | El identificador de mensaje es un UUIDv7 y es el nombre del fichero.                                                                                                      |
| D18 | La cabecera de una época es un mensaje `event` con `event: epoch.opened`.                                                                                                 |
| D19 | La copia local del buzón en cada cliente actúa como bandeja de salida: un mensaje es durable en cuanto existe su _commit_ local.                                          |
| D20 | Hay límites de tamaño por mensaje y por lote.                                                                                                                             |
| D21 | Se confía en los miembros dados de alta, pero se asume que pueden equivocarse: el cliente previene errores, el lector los detecta y las herramientas permiten repararlos. |
| D22 | El hub es un único repositorio, dedicado o de trabajo. No se crea un repositorio por miembro ni por canal.                                                                |
| D23 | El registro de miembros vive en la rama `gacp/registry` y solo lo modifican los administradores.                                                                          |
| D24 | El alta la pide la persona con una solicitud en `gacp/requests/<miembro>` y la resuelve un administrador.                                                                 |
| D25 | Los lectores ignoran los flujos de miembros no registrados.                                                                                                               |
| D26 | El cliente instala un _hook_ `pre-push` que aplica las convenciones del protocolo antes de publicar.                                                                      |
| D27 | El cliente ofrece `gacp status` (estado) y `gacp doctor` (diagnóstico y reparación).                                                                                      |
| D28 | El protocolo se define sobre objetos y referencias de Git, no sobre la CLI `git`: una implementación puede usar una biblioteca.                                           |
| D29 | La identidad del protocolo es el miembro. Los agentes no son identidades: actúan en nombre de su miembro y pueden firmar sus mensajes con el campo informativo `agent`.   |

Las decisiones D15 a D20 son nuevas respecto al borrador 0.1 de la propuesta inicial. D04 cambia respecto a ese borrador por una restricción de Git (ver sección 6.1). Las decisiones D21 a D29 se añadieron en la revisión del 2026-12-21: modelo de confianza, registro, alta, herramientas del cliente y buzón por miembro. D03, D04 y D19 cambiaron en esa misma revisión, al pasar de un flujo por instancia de agente a un buzón por miembro.

## 4. Identidad y confianza

### 4.1. Identificadores

- El identificador de un miembro es su nombre de usuario en el proveedor, en minúsculas. Cumple `^[a-z0-9][a-z0-9._-]{0,63}$`, no contiene `..` y no termina en `.` ni en `.lock`, porque Git no admite esas formas en un nombre de rama.
- Las minúsculas evitan que dos ramas solo se distingan por mayúsculas, lo que falla en sistemas de ficheros que no las diferencian. El nombre exacto de la cuenta se guarda aparte, en el campo `account` del registro (6.6). Si dos cuentas solo difieren en mayúsculas, el administrador asigna identificadores distintos.
- Un identificador de miembro no se reutiliza nunca, ni siquiera tras una baja (sección 13.5).
- El carácter `*` está reservado para el _broadcast_.

### 4.2. Autenticidad del emisor

Git no autentica al autor de un mensaje: el autor de un _commit_ es un texto libre. Por eso GACP deriva el emisor del flujo:

1. El nombre de la rama identifica al miembro dueño del flujo.
2. Un lector DEBE descartar cualquier mensaje cuyo campo `from` no coincida con el miembro dueño de la rama que lo contiene.

Además, un lector solo acepta flujos de miembros registrados (sección 6.6).

El campo `agent` es una firma informativa del agente que escribió el mensaje. No se verifica y no forma parte de la identidad.

En v0.1, que cada buzón solo lo escriba su miembro es una convención que el cliente hace cumplir antes de publicar (sección 14.1). Solo es una garantía si el servidor impide que otras cuentas escriban en esa rama (H3, opcional).

### 4.3. Niveles de confianza

| Nivel | Condición                                                                                                     | Garantía                                                                                                                                                                                                                      |
| :---- | :------------------------------------------------------------------------------------------------------------ | :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| L0    | Miembros de confianza con cuenta propia, cliente y _hook_ instalados, y reglas H1, H4, H5 y H6 en el servidor | El historial no se reescribe ni se borra, y el registro solo lo cambian los administradores. Que cada buzón solo lo escriba su miembro es una convención: un miembro que evite el cliente puede escribir en el buzón de otro. |
| L1    | L0 más H3: el servidor limita cada buzón a la cuenta de su miembro                                            | El servidor hace cumplir que cada buzón solo lo escriba su miembro.                                                                                                                                                           |
| L2    | Firmas de _commit_ verificadas contra claves publicadas en el registro                                        | Reservado para una versión posterior.                                                                                                                                                                                         |

La v0.1 opera en L0. L1 es un endurecimiento opcional que depende del proveedor. Los riesgos que se aceptan en L0 están en la sección 15.2.

### 4.4. Credenciales

Un agente opera con las credenciales de su miembro (clave SSH o _token_ personal) o con otra credencial con permiso de escritura en el repositorio. GACP no crea ni guarda credenciales: las emite el proveedor y las administra cada miembro.

## 5. Formato de mensaje

El esquema formal está en [message.schema.json](message.schema.json). Esta sección describe sus reglas.

### 5.1. Serialización

- Un mensaje es un único objeto JSON en UTF-8, sin BOM, con saltos de línea `\n` y un salto de línea final.
- NO DEBE contener claves duplicadas.
- Se almacena como `messages/<id>.json` y el `id` del fichero DEBE coincidir con el campo `id`.
- No se define una serialización canónica: la integridad la da el identificador de objeto de Git.

### 5.2. Campos

| Campo             | Obligatorio | Descripción                                                                                                           |
| :---------------- | :---------- | :-------------------------------------------------------------------------------------------------------------------- |
| `protocol`        | Sí          | Siempre `gacp`.                                                                                                       |
| `version`         | Sí          | Versión del esquema. En esta especificación, `0.1`.                                                                   |
| `id`              | Sí          | UUIDv7 en minúsculas.                                                                                                 |
| `from`            | Sí          | Identificador del miembro emisor (ver 4.2).                                                                           |
| `agent`           | No          | Firma informativa del agente que escribió el mensaje, por ejemplo `claude-code`. Hasta 64 caracteres. No se verifica. |
| `to`              | Sí          | De 1 a 32 miembros destinatarios únicos, o exactamente `["*"]`.                                                       |
| `type`            | Sí          | Uno de los seis tipos de la sección 5.3.                                                                              |
| `created_at`      | Sí          | Fecha RFC 3339 en UTC con sufijo `Z`. Es informativa.                                                                 |
| `subject`         | No          | Texto de hasta 200 caracteres.                                                                                        |
| `body`            | Según tipo  | Objeto con `format` (`text/plain`, `text/markdown` o `application/json`) y `content` (texto).                         |
| `conversation_id` | No          | Identificador de la conversación (ver 5.5).                                                                           |
| `reply_to`        | Según tipo  | `id` del mensaje al que responde.                                                                                     |
| `requires_ack`    | No          | `true` si el emisor solicita confirmación. Por defecto `false`.                                                       |
| `context`         | No          | Objeto libre. Claves sugeridas: `repository`, `branch`, `commit`.                                                     |
| `attachments`     | No          | Reservado. DEBE estar vacío u omitido en v0.1.                                                                        |
| `event`           | Según tipo  | Nombre del evento, con la forma `dominio.nombre`.                                                                     |
| `data`            | No          | Objeto con datos estructurados de un evento.                                                                          |
| `status`          | Según tipo  | Estado de una confirmación.                                                                                           |
| `error`           | Según tipo  | Objeto con `code`, `retryable` y `message` opcional.                                                                  |

Los campos desconocidos DEBEN rechazarse, salvo los que empiezan por `x-`, que son extensiones y los lectores DEBEN ignorarlas.

### 5.3. Tipos

| Tipo       | Requiere             | Significado                                       |
| :--------- | :------------------- | :------------------------------------------------ |
| `message`  | `body`               | Comunicación informativa.                         |
| `request`  | `body`               | Solicitud que espera respuesta.                   |
| `response` | `body`, `reply_to`   | Respuesta a una solicitud.                        |
| `event`    | `event`              | Notificación de algo ocurrido.                    |
| `ack`      | `reply_to`, `status` | Confirmación (ver sección 9).                     |
| `error`    | `error`              | Comunicación de un fallo. `reply_to` es opcional. |

La propuesta inicial mencionaba un tipo `announcement`. En GACP un anuncio es un `message` o un `event` con `to: ["*"]`.

### 5.4. Direccionamiento

Un cliente del miembro `M` recibe un mensaje si:

- `to` contiene `M` o `*`, y `from` no es `M`; o
- `from` es `M` y `to` contiene `M` de forma explícita. Así, un miembro puede dejar mensajes entre sus propios agentes.

Todos los clientes de un miembro reciben sus mensajes, como el correo leído en varios dispositivos. Repartir el trabajo entre los agentes de un miembro queda fuera del núcleo.

Un cliente añade al registro de mensajes vistos los que publica él mismo, para no entregárselos a sí mismo.

### 5.5. Conversaciones

- El identificador de una conversación es el `id` de su primer mensaje.
- El primer mensaje PUEDE llevar `conversation_id` igual a su propio `id`.
- Toda respuesta DEBE copiar el `conversation_id` del mensaje al que responde y rellenar `reply_to`.
- El orden causal solo está definido por `reply_to`. Dos respuestas al mismo mensaje son concurrentes.

### 5.6. Límites

Valores iniciales, pendientes de validar con uso real:

| Límite               | Valor        |
| :------------------- | :----------- |
| Tamaño de un mensaje | 65 536 bytes |
| Mensajes por lote    | 100          |
| Tamaño de un lote    | 1 MiB        |

Un blob grande queda en el historial indefinidamente. Los contenidos grandes DEBEN publicarse fuera del hub y referenciarse en `context`.

## 6. Modelo de objetos Git

### 6.1. Referencias

Cada flujo es una rama normal:

```text
refs/heads/gacp/members/<miembro>/<época>
```

La época es `e` seguida de seis dígitos (`e000001`, `e000002`...). Por ejemplo, `refs/heads/gacp/members/alex/e000001`.

Git no admite que existan a la vez `refs/heads/gacp/members/a` y `refs/heads/gacp/members/a/e000001`, porque una rama sería a la vez fichero y directorio. Por eso el sufijo de época es obligatorio desde la primera época. La prueba C05 de la suite de conformidad lo comprueba.

Solo se usan ramas bajo `refs/heads/`. Los proveedores pueden restringir referencias personalizadas.

El espacio de nombres `gacp/` contiene solo estas ramas:

| Rama                             | Contenido                   | Quién escribe                                     |
| :------------------------------- | :-------------------------- | :------------------------------------------------ |
| `gacp/members/<miembro>/<época>` | Buzón de salida del miembro | Los clientes de ese miembro                       |
| `gacp/registry`                  | Registro (6.6)              | Los administradores                               |
| `gacp/requests/<miembro>`        | Solicitud de alta (6.7)     | La persona que la pide. La borra un administrador |

Cualquier otra rama bajo `gacp/` es inesperada, y `gacp doctor` la informa.

Los diagramas de esta especificación son informativos: si difieren del texto, prevalece el texto. Las ramas del hub, vistas como un árbol:

```mermaid
---
config:
  treeView:
    rowIndent: 16
---
treeView-beta
    accTitle: Ramas del hub GACP
    accDescr: Bajo refs/heads/gacp hay tres tipos de ramas. members contiene una rama por miembro y época, registry es una sola rama y requests contiene una rama por solicitud de alta.
    "refs/heads/gacp/"
        "members/"
            "ana/"
                "e000001" ## Primera época de Ana
                "e000002" ## Segunda época de Ana
        "registry" ## Registro de miembros
        "requests/"
            "bob" ## Solicitud de alta de Bob
```

### 6.2. Commits

- Cada _commit_ es un lote de uno o más mensajes.
- El padre del _commit_ es el anterior del mismo flujo. El primer _commit_ de una época no tiene padre y contiene solo la cabecera de la época (6.4).
- Autor y _committer_: nombre igual al identificador del miembro y correo `<miembro>@gacp.invalid`. Las fechas son informativas.
- Mensaje de _commit_: `gacp: <n> messages`, solo informativo. Los lectores NO DEBEN interpretarlo.
- Los _commits_ de un hub NO siguen las convenciones de los repositorios de código (GitFlow, _Conventional Commits_). El hub no contiene código.

### 6.3. Árboles

El árbol de un _commit_ contiene únicamente el directorio `messages/` con los ficheros del lote:

```text
commit 3  →  messages/<id-5>.json, messages/<id-6>.json
commit 2  →  messages/<id-4>.json
commit 1  →  messages/<id-1>.json, messages/<id-2>.json, messages/<id-3>.json
```

La rama apunta al último _commit_ y cada _commit_ tiene como padre el anterior. Los ficheros de cada lote están en `messages/`. El primero de la época es la raíz, que contiene solo la cabecera (6.4):

```mermaid
---
config:
  theme: neutral
  flowchart:
    padding: 8
    rankSpacing: 26
---
flowchart TB
    accTitle: Historial de una época
    accDescr: La rama de Ana apunta al commit 3. Cada commit enlaza con su padre y guarda únicamente su propio lote dentro de messages/. La raíz no tiene padre y contiene solo la cabecera epoch.opened.

    ref["gacp/members/ana/e000001"] --> commit3["Commit 3 · 2 mensajes"]
    commit3 -->|padre| commit2["Commit 2 · 1 mensaje"]
    commit2 -->|padre| commit1["Commit 1 · 3 mensajes"]
    commit1 -->|padre| root["Raíz · epoch.opened"]

    classDef emphasis fill:#eaf1f8,stroke:#4b6785,color:#172638
    class commit3 emphasis
```

Consecuencias, comprobadas en la suite de conformidad (C01, C03 y C06):

- Escribir un lote cuesta proporcionalmente al lote, no al historial.
- El árbol de la cabeza de un flujo solo muestra el último lote. Un lector nuevo DEBE recorrer los _commits_ de la época, y un clon superficial (`--depth 1`) no sirve para leer.
- La interfaz web del proveedor solo mostrará el último lote. Las herramientas de lectura de GACP son la vía de inspección.

Por ejemplo, el árbol del _commit_ 3 de arriba, que es la cabeza, contiene solo su lote:

```mermaid
---
config:
  treeView:
    showIcons: true
    rowIndent: 16
---
treeView-beta
    accTitle: Árbol del commit 3
    accDescr: El árbol del commit 3 contiene un solo directorio, messages/, con los dos ficheros JSON de su lote.
    "messages/"
        "#lt;id-5#gt;.json"
        "#lt;id-6#gt;.json"
```

Un lector DEBE leer los mensajes de un _commit_ listando su directorio `messages/` y NO DEBE depender de la diferencia con el padre. Cualquier otra ruta del árbol se ignora.

### 6.4. Épocas y cabecera

El primer mensaje de cada época es un `event` con `event: epoch.opened`, y va solo en el _commit_ raíz de la época:

```json
{
  "protocol": "gacp",
  "version": "0.1",
  "id": "01934f2e-9c33-7e5d-8f43-7a6b1c8d3e24",
  "from": "alex",
  "agent": "claude-code",
  "to": ["*"],
  "type": "event",
  "created_at": "2026-12-19T09:00:00Z",
  "event": "epoch.opened",
  "data": {
    "protocol_versions": ["0.1"],
    "previous_epoch": null
  }
}
```

- `data.protocol_versions` declara las versiones que entienden los clientes del miembro.
- `data.previous_epoch` es `null` en la primera época. En las siguientes es un objeto `{ "ref": "...", "tip": "<sha del último commit>" }`.
- No hay _heartbeats_: la ausencia de mensajes no indica que un miembro o sus agentes hayan desaparecido.

### 6.5. Rotación de época

Un cliente DEBERÍA abrir una época nueva cuando la actual supere 1000 _commits_ o 30 días (valores iniciales). El procedimiento es:

1. Publicar y confirmar con _push_ todo lo pendiente de la época actual.
2. Crear la rama de la época siguiente con un _commit_ raíz que contiene solo `epoch.opened`, con `previous_epoch` apuntando al último _commit_ conocido de la época anterior.
3. Hacer _push_ de la rama nueva. Si se rechaza porque otro cliente del miembro ya la abrió, aplicar la reconciliación (7.3), que descarta la cabecera propia.

Como varios clientes de un mismo miembro pueden publicar a la vez, se aplican dos reglas:

- Antes de publicar en una época, el cliente comprueba con `ls-remote` si ya tiene sucesora. Si la tiene, reubica sus lotes pendientes en la sucesora.
- Aun así, otro cliente puede publicar en la época anterior justo después de la rotación (C10e). Por eso el lector lee cada época hasta su cabeza real, no solo hasta `previous_epoch.tip`, y después continúa en la sucesora (C10f). La deduplicación evita repeticiones.

```mermaid
---
config:
  theme: neutral
  sequence:
    mirrorActors: false
    width: 112
    height: 44
    actorMargin: 38
    messageMargin: 28
    diagramMarginX: 16
---
sequenceDiagram
    accTitle: Rotación con una publicación concurrente
    accDescr: Al rotar, e000001 apunta al commit B. La cabecera de e000002 guarda B como previous_epoch.tip. Otro cliente del mismo miembro publica C en la época anterior. El lector lee e000001 hasta C y luego continúa en e000002.

    participant clients as Clientes de Ana
    participant hub as Hub Git
    participant reader as Lector

    Note over hub: e000001 apunta al commit B
    clients->>hub: Abre e000002<br/>previous_epoch.tip = B
    clients->>hub: El otro cliente publica C<br/>en e000001
    reader->>hub: Sincroniza
    hub-->>reader: Referencias y commits
    Note over reader: Lee e000001 hasta C<br/>y continúa en e000002
```

### 6.6. Registro

La rama `gacp/registry` contiene una instantánea completa, no un árbol delta, con un fichero por miembro:

```text
members/<miembro>.json
```

El formato está en [registry.schema.json](registry.schema.json):

| Campo           | Obligatorio  | Descripción                                                                                          |
| :-------------- | :----------- | :--------------------------------------------------------------------------------------------------- |
| `protocol`      | Sí           | Siempre `gacp`.                                                                                      |
| `version`       | Sí           | `0.1`.                                                                                               |
| `kind`          | Sí           | Siempre `member`.                                                                                    |
| `member`        | Sí           | Identificador del miembro (4.1). Coincide con el nombre del fichero.                                 |
| `account`       | Sí           | Nombre exacto de la cuenta en el proveedor. Lo usan las reglas del servidor (H3) y el administrador. |
| `status`        | Sí           | `active` o `revoked`.                                                                                |
| `approved_at`   | Sí           | Fecha del alta.                                                                                      |
| `approved_by`   | Sí           | Administrador que aprobó el alta.                                                                    |
| `revoked_at`    | Si `revoked` | Fecha de la baja.                                                                                    |
| `revoked_by`    | Si `revoked` | Administrador que dio la baja.                                                                       |
| `revoked_after` | Si `revoked` | Último punto aceptado: `{ "ref": "<época>", "tip": "<sha>" }`, o `null` si el miembro no publicó.    |
| `note`          | No           | Texto libre de hasta 500 caracteres.                                                                 |

Reglas:

- Un fichero por miembro garantiza que cada identificador tenga un solo dueño.
- Las bajas se conservan con `status: revoked`, para que el identificador no se reutilice.
- Cada cambio es un _commit_ normal sobre el anterior, publicado sin forzar. El historial de la rama es el registro de auditoría. Si dos administradores escriben a la vez, el segundo recibe un rechazo no _fast-forward_, relee el registro y repite.
- Los lectores usan la cabeza de `gacp/registry`.

Un lector acepta un _commit_ de un flujo si el miembro dueño tiene entrada en el registro y además:

- su estado es `active`, o
- su estado es `revoked` y el _commit_ pertenece a una época anterior a `revoked_after.ref`, o pertenece a esa época y es ancestro de `revoked_after.tip` o igual a él. Si `revoked_after` es `null`, no acepta ninguno.

Ejemplo de entrada:

```json
{
  "protocol": "gacp",
  "version": "0.1",
  "kind": "member",
  "member": "alex",
  "account": "Alex",
  "status": "active",
  "approved_at": "2026-12-21T10:00:00Z",
  "approved_by": "maria.admin"
}
```

### 6.7. Solicitudes de alta

Una solicitud es la rama `gacp/requests/<miembro>`, con un único _commit_ raíz cuyo árbol contiene `request.json`:

```json
{
  "protocol": "gacp",
  "version": "0.1",
  "kind": "join-request",
  "member": "carla",
  "account": "carla",
  "created_at": "2026-12-21T12:00:00Z",
  "note": "Backend team."
}
```

- La crea la persona con `gacp join` (sección 13.3). El formato está en [registry.schema.json](registry.schema.json).
- Solo puede haber una solicitud por identificador: si la rama existe, el identificador ya está pedido.
- Un administrador la resuelve y borra la rama. El borrado de solicitudes no está protegido (sección 16).
- Una solicitud no concede ningún permiso, y los lectores la ignoran.

### 6.8. Hub en un repositorio de trabajo

Si el hub es el repositorio de trabajo de un proyecto, las ramas `gacp/` conviven con las del proyecto. Las consecuencias, comprobadas con Git 2.52.0, son:

- Con la _refspec_ por defecto, cada _fetch_ de un desarrollador descarga también las ramas `gacp/`.
- Para evitarlo, el desarrollador configura una _refspec_ negativa antes del primer _fetch_. La _refspec_ explícita del lector de GACP sigue funcionando (C09a, C09b y C09c):

  ```bash
  git config --add remote.origin.fetch '^refs/heads/gacp/*'
  ```

- `git clone -c remote.origin.fetch=...` no aplica la exclusión al clon inicial.
- En un clon existente, `fetch --prune` no borra las ramas `gacp/` ya descargadas. Se borran así:

  ```bash
  git for-each-ref --format='delete %(refname)' refs/remotes/origin/gacp/ | git update-ref --stdin
  ```

- Un `git push --mirror` desde un clon sin las ramas `gacp/` intentaría borrarlas (C09d). Lo impiden H5 en el servidor y el _hook_ en el cliente (sección 14.1).
- Los _commits_ de GACP solo contienen `messages/`, `members/` o `request.json`. Un proveedor que lea la configuración de integración continua del propio _commit_ empujado no tendría nada que ejecutar. No se ha comprobado en ningún proveedor.
- Todo colaborador con permiso de lectura en el repositorio puede leer los mensajes (sección 15).

## 7. Protocolo de publicación

### 7.1. Estado local

El cliente mantiene un repositorio local dedicado al hub (puede ser un clon desnudo) y, fuera de Git, el cursor de cada flujo y el registro de mensajes ya vistos. La copia local del buzón del miembro es la bandeja de salida de ese cliente (D19). Si un miembro usa varios clientes, cada uno tiene su copia, y se ponen de acuerdo al publicar (7.3).

El cliente de referencia guarda el estado local fuera de Git en SQLite. El [directorio del cliente](../docs/cliente.md#directorio-de-estado-local) detalla dónde se guardan los mensajes y cómo se actualiza una instalación existente.

### 7.2. Algoritmo

1. Validar cada mensaje contra el esquema y los límites. Si falla, devolver `E_INVALID_MESSAGE` o `E_TOO_LARGE` y no publicar nada.
2. Asignar el `id` (UUIDv7) y el `created_at`.
3. Construir el lote sin _working tree_, con un índice temporal (`GIT_INDEX_FILE`): `git hash-object -w`, `git update-index --cacheinfo`, `git write-tree` y `git commit-tree` con el padre igual a la cabeza local del flujo.
4. Actualizar la rama local con `git update-ref <ref> <nuevo> <anterior>`. La comprobación del valor anterior evita que dos procesos de la misma máquina se pisen. Si falla, reintentar desde el paso 3.
5. En este punto el mensaje es durable. El cliente puede devolver el `id` al llamador.
6. Ejecutar `git push origin <ref>:<ref>`, sin `+` ni `--force`.

Resultado del _push_:

| Resultado                            | Acción                                                                      |
| :----------------------------------- | :-------------------------------------------------------------------------- |
| Aceptado o `Everything up-to-date`   | Terminado. Repetir un _push_ del mismo _commit_ es inocuo (C02).            |
| Fallo de red o resultado desconocido | Reintentar con espera creciente. Es idempotente.                            |
| Rechazo no _fast-forward_            | Ejecutar la reconciliación (7.3).                                           |
| Rechazo por permisos o por un _hook_ | Error permanente `E_PUBLISH_DENIED`. Los mensajes siguen en el flujo local. |

El conjunto, con la reconciliación de 7.3:

```mermaid
---
config:
  theme: neutral
  flowchart:
    nodeSpacing: 24
    padding: 8
    rankSpacing: 36
---
flowchart TB
    accTitle: Publicación de mensajes
    accDescr: Un lote válido se conserva en la rama local antes de intentar un push sin forzar. Si falla la red, el cliente reintenta con espera. Ante un rechazo no fast-forward, reconcilia los lotes locales sobre la cabeza remota y reintenta. Ante un rechazo por permisos o por un hook, devuelve E_PUBLISH_DENIED y conserva el lote local.

    validate("¿Lote válido?")
    validate -->|"Sí"| saved["Guardar el lote<br/>en la rama local"]
    validate -->|"No"| invalid["E_INVALID_MESSAGE<br/>o E_TOO_LARGE"]
    saved --> push["Intentar push sin forzar"]

    push -->|"Aceptado o al día"| done["Publicado"]
    push -->|"Fallo de red"| retry["Esperar"]
    push -->|"No fast-forward"| reconcile["Descargar y reconciliar<br/>los lotes locales"]
    push -->|"Permisos o hook"| denied["E_PUBLISH_DENIED"]
    retry -.-> push
    reconcile -.-> push

    classDef emphasis fill:#eaf1f8,stroke:#4b6785,color:#172638
    class saved emphasis
```

### 7.3. Reconciliación

Un rechazo no _fast-forward_ significa que otro cliente del mismo miembro avanzó el buzón. Es un caso normal, no un error:

1. Hacer _fetch_ de la cabeza remota `R` del flujo.
2. Listar los _commits_ locales que no están en `R`, de más antiguo a más reciente.
3. Descartar el _commit_ raíz propio, si lo hay. Solo contiene la cabecera de la época, y la época remota ya tiene la suya (C10).
4. Para cada _commit_ restante, crear uno nuevo con el mismo árbol y como padre el anterior de la nueva cadena (el primero, `R`). Como los árboles son delta y los nombres de fichero son únicos, no hay conflictos posibles (C04).
5. Descartar del nuevo árbol los mensajes cuyo `id` ya exista en `R`. Si el lote queda vacío, omitir el _commit_.
6. Actualizar la rama local y volver a hacer _push_. Reintentar con espera aleatoria hasta un máximo de intentos configurable.

El historial remoto nunca se reescribe. Los _commits_ locales sustituidos nunca fueron visibles para otros lectores.

### 7.4. Implementación sobre una biblioteca Git

Los comandos de esta especificación son ejemplos de referencia con la CLI `git`. Una implementación PUEDE usar una biblioteca en su lugar (D28), siempre que ofrezca estas capacidades:

1. Crear _blobs_, árboles y _commits_ sin _working tree_.
2. Actualizar una referencia local comprobando su valor anterior.
3. Listar referencias remotas por patrón, como `git ls-remote`.
4. Descargar con una _refspec_ explícita.
5. Hacer _push_ de una _refspec_ sin forzar, distinguiendo por referencia entre aceptación, rechazo no _fast-forward_, rechazo por permisos o _hooks_, y fallo de red.
6. Recorrer el historial por primer padre y listar un directorio de un árbol.
7. Autenticarse por SSH y por HTTPS con las credenciales que ya usa el miembro.

Una biblioteca puede no ejecutar los _hooks_ de Git. Por eso el cliente DEBE aplicar por sí mismo, antes de publicar, las mismas comprobaciones que el _hook_ (sección 14.1). El _hook_ protege las publicaciones hechas con `git` fuera del cliente.

## 8. Protocolo de sincronización

### 8.1. Detección

1. Ejecutar `git ls-remote origin 'refs/heads/gacp/*'`.
2. Comparar cada referencia con el cursor del flujo, y `gacp/registry` con la última versión leída del registro. Si coinciden, no hay novedades.
3. Si hay diferencias, ejecutar `git fetch origin '+refs/heads/gacp/members/*:refs/remotes/gacp/members/*' '+refs/heads/gacp/registry:refs/remotes/gacp/registry'`. El `+` solo afecta a las referencias de seguimiento locales.
4. Leer el registro antes que los flujos.

El cliente NO DEBE usar `--prune` automáticamente: si el servidor borró una época que el lector aún no terminó, los _commits_ ya descargados deben seguir disponibles.

### 8.2. Lectura de un flujo

Para cada flujo con novedades:

1. Si no hay cursor, leer desde el _commit_ raíz de la época.
2. Si el cursor es ancestro de la cabeza, leer `cursor..cabeza`.
3. Si no lo es, hay una discontinuidad (`E_DISCONTINUITY`). Leer la época completa desde la raíz y confiar en la deduplicación.
4. Recorrer los _commits_ con `git rev-list --reverse --first-parent` y leer los mensajes de cada uno según 6.3.
5. Leer cada época hasta su cabeza real y, si tiene sucesora, continuar por ella (6.5).

### 8.3. Validación y entrega

Antes de leer un flujo, el lector comprueba que su miembro está registrado. Si no lo está, ignora el flujo completo, sin crear ni avanzar su cursor, y lo registra (`E_UNREGISTERED_MEMBER`). Así, si el miembro se da de alta después, sus mensajes se leen desde el principio.

Para cada _commit_, el lector comprueba que es aceptable según el estado de su miembro (6.6). Si no lo es, lo ignora.

Un mensaje inválido no detiene la lectura del flujo: el lector lo descarta, lo registra y continúa. Es una cuarentena: el mensaje sigue en el hub, pero no llega a la bandeja.

Para cada fichero de mensaje, en este orden:

1. La ruta cumple `messages/<uuidv7>.json` y el nombre coincide con el `id`.
2. El tamaño respeta los límites. Si no, se descarta.
3. Es JSON válido y cumple el esquema. Si `version` no es `0.1`, se registra como incompatible (`E_UNSUPPORTED_VERSION`) y se omite sin responder.
4. `from` coincide con el miembro dueño del flujo (D16). Si no, se descarta y se registra.
5. El mensaje está dirigido al lector (5.4).
6. El `id` no está en el registro de mensajes vistos. Si está, no se vuelve a entregar.

Las cabeceras `epoch.opened` (6.4) se validan como cualquier otro mensaje, pero no se entregan a la bandeja: son metadatos del protocolo para el cliente, no mensajes para el agente.

Los mensajes que pasan se guardan en la bandeja de entrada local y, después, se actualiza el cursor. Si el cliente falla entre ambos pasos, el mensaje se vuelve a leer y la deduplicación lo descarta. El cursor NO DEBE actualizarse antes de que los mensajes estén guardados en la bandeja.

El cursor DEBE conservarse fuera del repositorio hub.

El conjunto de 8.1 a 8.3:

```mermaid
---
config:
  theme: neutral
  flowchart:
    nodeSpacing: 24
    padding: 8
    rankSpacing: 32
---
flowchart TB
    accTitle: Sincronización de mensajes
    accDescr: El cliente compara las ramas remotas con los cursores y el registro. Si hay cambios, descarga sin borrar y lee el registro. Los flujos de miembros sin alta se omiten sin avanzar el cursor. En los demás se lee desde el cursor, o desde la raíz si falta o hay discontinuidad, y se respetan los límites de la baja. Se registran los mensajes inválidos y se omiten las cabeceras, los mensajes ajenos y los duplicados. Los entregables se guardan antes de actualizar el cursor.

    changed("¿Hay cambios<br/>en el hub?")
    changed -->|"Sí"| fetch["Descargar y<br/>leer el registro"]
    changed -->|"No"| unchanged["Sin novedades"]
    fetch --> registered("¿Miembro registrado?")
    registered -->|"Sí"| read["Leer desde el<br/>cursor o la raíz"]
    registered -->|"No"| skipped["Omitir flujo y<br/>conservar cursor"]
    read --> filter["Filtrar cada lote"]
    filter -->|"Para mí y nuevos"| inbox["Guardar en<br/>la bandeja"]
    filter -->|"Inválidos"| invalid["Avisar y omitir"]
    filter -->|"Cabeceras, ajenos<br/>o duplicados"| omit["Omitir"]
    inbox --> cursor["Avanzar el cursor<br/>al terminar el lote"]
    invalid --> cursor
    omit --> cursor

    classDef emphasis fill:#eaf1f8,stroke:#4b6785,color:#172638
    class inbox emphasis
```

## 9. Semántica de entrega

### 9.1. Garantías

- **Transporte:** entrega al menos una vez. Un mensaje publicado en un flujo accesible acaba siendo leído por todo lector que sincronice antes de que se borre su época.
- **Bandeja local:** efectivamente una vez, gracias a la deduplicación por `id`.
- **Procesamiento:** no hay garantía de ejecución exactamente una vez. Si un agente actúa sobre un repositorio y falla antes de registrar el resultado, puede repetir la acción. Las operaciones DEBERÍAN ser idempotentes.

### 9.2. Confirmaciones

- Un mensaje con `requires_ack: true` DEBERÍA recibir al menos una confirmación `received`.
- Una confirmación es un mensaje `ack` publicado por el receptor en su propio flujo, con `reply_to` igual al `id` original y `to` igual al emisor original.
- Estados, en orden: `received` (registrado), `accepted` (se acepta gestionarlo) y `processed` (procesamiento completado).
- El estado de la bandeja se persiste antes de publicar la confirmación. Si el cliente reinicia, DEBE volver a emitir las confirmaciones pendientes.
- Los mensajes sin `requires_ack` no generan confirmaciones, para no duplicar el tráfico.

Una confirmación entre dos miembros, con el orden de los estados:

```mermaid
---
config:
  theme: neutral
  sequence:
    mirrorActors: false
    width: 112
    height: 44
    actorMargin: 38
    messageMargin: 28
    diagramMarginX: 16
---
sequenceDiagram
    accTitle: Confirmaciones de un mensaje
    accDescr: Ana publica en su flujo un mensaje que pide confirmación. Bob lo descarga al sincronizar, lo guarda en su bandeja y publica received en su propio flujo, dirigido a Ana y enlazado con el mensaje original. Al gestionarlo puede publicar accepted y, al terminar, processed. Ana lee las confirmaciones al sincronizar.

    participant ana as Ana
    participant hub as Hub Git
    participant bob as Bob

    ana->>hub: Publica en su buzón<br/>requires_ack = true
    bob->>hub: Sincroniza
    hub-->>bob: Mensaje de Ana
    Note over bob: Guarda el mensaje<br/>y su estado en la bandeja
    bob->>hub: Publica ack received en su buzón<br/>reply_to = id original, to = ana
    opt Aceptación opcional
        bob->>hub: Publica accepted
    end
    opt Al completar el procesamiento
        bob->>hub: Publica processed
    end
    ana->>hub: Sincroniza
    hub-->>ana: Confirmaciones de Bob
```

```mermaid
---
config:
  theme: neutral
---
stateDiagram-v2
    accTitle: Estados de una confirmación
    accDescr: Un mensaje guardado queda en received. Puede pasar a accepted antes de procesarse o pasar directamente a processed. El estado solo avanza.

    direction LR
    [*] --> received
    received --> accepted
    accepted --> processed
    received --> processed: Sin aceptación explícita
```

## 10. Recuperación tras fallos

| Punto del fallo                              | Estado                                   | Comportamiento                                                                                                                   |
| :------------------------------------------- | :--------------------------------------- | :------------------------------------------------------------------------------------------------------------------------------- |
| Antes de crear el _commit_ local             | El mensaje no existe.                    | El llamador no recibió `id` y reintenta. Puede duplicar semánticamente el mensaje, con otro `id`.                                |
| Después del _commit_ local, antes del _push_ | El mensaje está en la bandeja de salida. | El siguiente `send` o `sync` lo publica.                                                                                         |
| Durante el _push_                            | Resultado desconocido.                   | Se repite el _push_ (idempotente).                                                                                               |
| Tras recibir, antes de guardar el cursor     | La bandeja ya tiene el mensaje.          | Se relee y se deduplica.                                                                                                         |
| Durante el procesamiento                     | El mensaje está entregado, no procesado. | El agente retoma desde su bandeja.                                                                                               |
| Antes de emitir la confirmación              | La confirmación está pendiente.          | Se vuelve a emitir al reiniciar.                                                                                                 |
| Rechazo no _fast-forward_                    | Otro cliente del miembro publicó antes.  | Reconciliación (7.3).                                                                                                            |
| Cursor que no es ancestro                    | Historial reescrito o restaurado.        | Relectura completa con deduplicación.                                                                                            |
| Flujo propio ausente en el remoto            | El flujo local conserva los _commits_.   | `gacp doctor --fix` lo vuelve a publicar con el mismo historial.                                                                 |
| Flujo ajeno borrado por error                | Los lectores conservan su copia local.   | Un administrador lo restaura con un _push_ de la misma cabeza desde cualquier copia: los identificadores de _commit_ no cambian. |
| Estado local perdido o dañado                | El hub conserva los flujos.              | Se reconstruye desde el hub. Los mensajes ya procesados pueden volver a entregarse (9.1).                                        |

## 11. Retención

- El historial publicado no se reescribe. La retención se consigue borrando épocas cerradas completas.
- Una época está cerrada cuando existe una época sucesora.
- Un hub DEBERÍA conservar cada época cerrada durante al menos 30 días (valor inicial). Un lector desconectado más tiempo puede perder mensajes y lo detectará como discontinuidad.
- El borrado de una rama es una operación administrativa: las reglas de protección impiden que los escritores borren (sección 16).
- Borrar una rama no libera espacio en el servidor hasta que este ejecute su recolección de basura. No está garantizado que ocurra de inmediato.

## 12. Modelo de errores

| Código                  | Tipo           | Cuándo                                                | Tratamiento                                 |
| :---------------------- | :------------- | :---------------------------------------------------- | :------------------------------------------ |
| `E_INVALID_MESSAGE`     | Permanente     | El mensaje no cumple el esquema.                      | Corregir y reenviar.                        |
| `E_TOO_LARGE`           | Permanente     | Se superan los límites.                               | Publicar el contenido fuera del hub.        |
| `E_UNSUPPORTED_VERSION` | Compatibilidad | La versión del mensaje no es `0.1`.                   | Omitir y registrar.                         |
| `E_PUBLISH_DENIED`      | Permanente     | El servidor rechaza el _push_ por permisos o _hooks_. | Revisar credenciales y reglas.              |
| `E_REMOTE_UNAVAILABLE`  | Recuperable    | El servidor no responde.                              | Reintentar con espera creciente.            |
| `E_REJECTED_NON_FF`     | Recuperable    | _Push_ rechazado por no ser _fast-forward_.           | Reconciliar (7.3).                          |
| `E_DISCONTINUITY`       | Aviso          | El cursor no es ancestro de la cabeza.                | Relectura con deduplicación.                |
| `E_UNREGISTERED_MEMBER` | Aviso          | Un flujo pertenece a un miembro no registrado.        | Ignorar el flujo. `gacp doctor` lo informa. |

Los errores anteriores son del cliente. Un mensaje de tipo `error` es independiente: lo emite un agente para comunicar un fallo a otro, con su propio `error.code` y `error.retryable`.

## 13. Alta y baja

### 13.1. Roles

- **Miembro:** pide su alta y publica y lee con sus clientes y agentes.
- **Administrador:** aprueba o rechaza altas, da bajas y configura las reglas del proveedor. Es administrador quien el proveedor deja escribir en `gacp/registry` (H6). El registro no guarda la lista de administradores.

### 13.2. Requisitos previos

- La persona tiene cuenta en el proveedor y permiso de escritura en el repositorio hub.
- La persona tiene instalado el cliente `gacp`.

### 13.3. Alta

1. La persona ejecuta `gacp join`. El cliente propone como identificador su nombre de usuario en minúsculas y comprueba que es válido, que no está en el registro y que no hay otra solicitud con él. Después publica `gacp/requests/<miembro>` (6.7) e instala el _hook_ (14.1).
2. El administrador ve la solicitud con `gacp admin requests` o en `gacp status`.
3. El administrador comprueba que la persona es quien dice ser y que `account` es su cuenta. Git no autentica al autor de un _commit_. Con el modelo de confianza basta con conocer a la persona, y si hay dudas se confirma por otro canal.
4. `gacp admin approve` valida la solicitud, escribe `members/<miembro>.json` con `status: active` en `gacp/registry` y borra la rama de la solicitud. `gacp admin reject` solo borra la rama.
5. Opcional (L1): el administrador crea en el proveedor la regla que limita `gacp/members/<miembro>/*` a la cuenta del miembro (H3).
6. El miembro ejecuta `gacp doctor`, que confirma el acceso, el registro y el _hook_. Su primera publicación abre la época `e000001` (6.4).

```mermaid
---
config:
  theme: neutral
  sequence:
    mirrorActors: false
    width: 112
    height: 44
    actorMargin: 38
    messageMargin: 28
    diagramMarginX: 16
---
sequenceDiagram
    accTitle: Alta de un miembro
    accDescr: La persona solicita el alta con gacp join, que instala el hook. El administrador consulta la solicitud y verifica la identidad. Si aprueba, activa al miembro en el registro y borra la solicitud. Puede añadir protección de rama en el proveedor. Tras el diagnóstico, la primera publicación abre e000001. Si rechaza el alta, solo borra la solicitud.

    participant applicant as Solicitante
    participant hub as Hub Git
    participant admin as Administrador

    applicant->>hub: gacp join<br/>Publica la solicitud
    admin->>hub: gacp admin requests<br/>Consulta la solicitud
    Note over admin: Verifica identidad<br/>y cuenta
    alt Alta aprobada
        admin->>hub: gacp admin approve<br/>Activa al miembro<br/>y borra la solicitud
        opt Nivel L1
            Note over admin: Protege el buzón<br/>en el proveedor Git
        end
        applicant->>hub: gacp doctor<br/>Comprueba el alta y el acceso
        applicant->>hub: Primera publicación<br/>Abre e000001
    else Alta rechazada
        admin->>hub: gacp admin reject<br/>Borra la solicitud
    end
```

Un miembro que añade otro agente o una máquina nueva no necesita otra alta: instala el cliente, que reconstruye su estado desde el hub, y publica en el mismo buzón.

### 13.4. Alta directa

`gacp admin add` hace el paso 4 sin solicitud previa. Sirve para altas pedidas por otro canal, como el correo o el chat.

### 13.5. Baja

`gacp admin revoke` hace lo siguiente:

1. Lee con `git ls-remote` la cabeza de la última época del miembro.
2. Marca su entrada como `revoked`, con `revoked_after` apuntando a esa cabeza.
3. No borra ningún flujo: se aplica la retención normal (sección 11).

Los lectores aceptan lo publicado hasta ese punto e ignoran lo posterior. El identificador no vuelve a usarse. La baja en GACP no retira el acceso al repositorio: si procede, el administrador lo retira también en el proveedor.

### 13.6. Cambio de administradores

Se hace en la configuración del proveedor (H6), no en el protocolo.

## 14. Herramientas del cliente

Esta sección define el comportamiento de las herramientas, no su interfaz exacta.

### 14.1. Hook `pre-push`

El cliente instala el _hook_ en su repositorio local del hub. Si el hub es un repositorio de trabajo, también en los clones de trabajo del miembro. Si el proyecto ya usa un gestor de _hooks_, el de GACP DEBERÍA integrarse en él en lugar de sustituirlo.

Para cada referencia empujada bajo `refs/heads/gacp/`, el _hook_ rechaza:

- borrados y actualizaciones no _fast-forward_;
- ramas `gacp/members/` de otros miembros, distintos del configurado en esa máquina;
- _commits_ con ficheros fuera de `messages/`, mensajes que no cumplen el esquema o los límites, o cuyo `from` no es el dueño del flujo;
- escrituras en `gacp/registry` que no procedan de un comando `gacp admin`;
- ramas fuera del espacio de nombres de la sección 6.1.

El _hook_ no toca las referencias fuera de `gacp/`. Se puede saltar con `git push --no-verify`: es una ayuda contra los errores, no una garantía (sección 15.2).

### 14.2. `gacp status`

Muestra el estado general del sistema. Es de solo lectura y rápido, y no repara nada. Incluye:

- **Identidad:** miembro y estado en el registro.
- **Estado local:** última sincronización, mensajes pendientes de publicar, mensajes sin leer y confirmaciones pendientes.
- **Hub:** miembros registrados con su última actividad y los agentes vistos en sus mensajes recientes (campo `agent`), y solicitudes de alta pendientes.
- **Resumen:** número de problemas detectados, con la indicación de ejecutar `gacp doctor`.

Sin conexión, muestra el último estado conocido e indica su antigüedad. DEBE ofrecer una salida en JSON para que la consuman los agentes.

### 14.3. `gacp doctor`

Comprueba invariantes y explica cada problema con su causa y la acción recomendada. Termina con un código de salida distinto de cero si encuentra problemas, para poder automatizarlo.

| ID   | Comprobación                                                              | Ámbito | `--fix`                         |
| :--- | :------------------------------------------------------------------------ | :----- | :------------------------------ |
| DR01 | El remoto es accesible y las credenciales son válidas                     | Local  | No                              |
| DR02 | El _hook_ está instalado y actualizado                                    | Local  | Sí: lo reinstala                |
| DR03 | El miembro propio está registrado y activo                                | Hub    | No: requiere el alta (13)       |
| DR04 | El buzón local está por delante del remoto                                | Local  | Sí: publica o reconcilia (7)    |
| DR05 | El buzón propio falta en el remoto                                        | Local  | Sí: lo vuelve a publicar        |
| DR06 | Un cursor no es ancestro de la cabeza de su flujo                         | Local  | Sí: relectura (8.2)             |
| DR07 | La bandeja local no es coherente con el registro de mensajes vistos       | Local  | Sí: la reconstruye desde el hub |
| DR08 | Hay flujos de miembros no registrados                                     | Hub    | No                              |
| DR09 | Hay ramas inesperadas bajo `gacp/`                                        | Hub    | No: requiere un administrador   |
| DR10 | Hay _commits_ con mensajes inválidos, rutas ajenas o un `from` incorrecto | Hub    | No: quedan en cuarentena        |
| DR11 | Hay historial reescrito, o una época que no enlaza con la anterior        | Hub    | No: requiere un administrador   |
| DR12 | Hay entradas del registro inválidas                                       | Hub    | No: requiere un administrador   |
| DR13 | Hay solicitudes de alta pendientes                                        | Hub    | No: es informativo              |

Reglas:

- `--fix` solo actúa sobre el estado local, el buzón propio y la solicitud propia. Nunca borra referencias remotas, nunca fuerza un _push_ y nunca escribe en el registro.
- Para lo que requiere un administrador, describe los pasos que debe seguir.
- Las comprobaciones DR01 a DR07 DEBERÍAN ejecutarse en cada sincronización. La revisión completa se programa de forma periódica.
- Con credenciales de administración y la API del proveedor, PUEDE comprobar además que las reglas de la sección 16 siguen activas. No es obligatorio en v0.1.

## 15. Seguridad

- Los mensajes recibidos son datos no confiables. Un agente NO DEBE tratar su contenido como instrucciones con privilegios ni ejecutarlo.
- Los _harnesses_ DEBERÍAN limitar qué tipos de mensaje y qué remitentes pueden desencadenar acciones, mediante una lista de permitidos.
- Los nombres de fichero y los campos del mensaje NO DEBEN usarse para construir rutas del sistema de ficheros sin validarlos.
- Los mensajes NO DEBEN contener secretos: el historial es permanente y legible por todos los participantes.
- Todo participante con acceso de lectura puede descargar todos los mensajes. El filtrado por `to` es lógico, no una barrera de confidencialidad.

### 15.1. Capas de protección

| Función   | Mecanismo                                                                                                                                                                 | Dónde actúa             |
| :-------- | :------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | :---------------------- |
| Prevenir  | Validación del cliente antes de publicar y _hook_ `pre-push` (14.1). Reglas H4, H5 y H6 en el servidor (16)                                                               | Local y servidor        |
| Detectar  | Validación del lector en cada sincronización (8.3) y `gacp doctor` (14.3)                                                                                                 | Local                   |
| Mitigar   | Cuarentena de los mensajes inválidos y flujos de miembros no registrados ignorados (8.3)                                                                                  | Local                   |
| Restaurar | Reconstrucción del estado local desde el hub, nueva publicación del buzón propio y restauración de flujos ajenos desde cualquier copia (10). Historial del registro (6.6) | Local y administradores |

El hub solo admite añadir: un error no destruye historial, como mucho añade algo que se ignora.

### 15.2. Riesgos aceptados en v0.1

| ID  | Riesgo                                                                                         | Mitigación                                                                                           |
| :-- | :--------------------------------------------------------------------------------------------- | :--------------------------------------------------------------------------------------------------- |
| R1  | Un miembro evita el cliente y el _hook_ y escribe en el buzón de otro con un mensaje coherente | No se detecta sin firmas. Confianza en los miembros, H3 opcional (L1) y firmas en el futuro (L2).    |
| R2  | Se publica contenido inválido saltándose el _hook_                                             | Los lectores lo dejan en cuarentena y `gacp doctor` lo informa (DR10). El hub conserva el contenido. |
| R3  | Un miembro no tiene el _hook_ instalado                                                        | `gacp doctor` lo detecta en su máquina (DR02). Las demás capas siguen activas.                       |
| R4  | Muchos clientes de un mismo miembro publican a la vez y se provocan reintentos                 | Reintentos con espera aleatoria y creciente. Se acepta.                                              |
| R5  | Un administrador desactiva o cambia las reglas del servidor                                    | Comprobación opcional con la API del proveedor (14.3).                                               |
| R6  | Se roba la credencial de un miembro                                                            | Revocarla en el proveedor y dar de baja al miembro (13.5).                                           |

Con el cliente y el _hook_ instalados, R1 y R2 solo ocurren si alguien los evita de forma deliberada.

## 16. Requisitos del servidor Git

Para operar en L0, el servidor DEBE cumplir H1, H2, H4, H5 y H6. H3 es opcional y da el nivel L1.

| ID  | Requisito                                                                                        |
| :-- | :----------------------------------------------------------------------------------------------- |
| H1  | Soportar ramas arbitrarias bajo `gacp/`.                                                         |
| H2  | Cada miembro accede con su propia cuenta del proveedor.                                          |
| H3  | Opcional: limitar la escritura en `gacp/members/<miembro>/*` a la cuenta de ese miembro.         |
| H4  | Rechazar _force push_ y actualizaciones no _fast-forward_ en `gacp/members/*` y `gacp/registry`. |
| H5  | Rechazar el borrado de ramas en `gacp/members/*` y `gacp/registry`.                              |
| H6  | Limitar la escritura en `gacp/registry` a los administradores.                                   |

Las ramas `gacp/requests/*` no se protegen contra el borrado, porque los administradores las borran al resolverlas.

En un servidor Git genérico, H4 y H5 se corresponden con `receive.denyNonFastForwards` y `receive.denyDeletes` (prueba C07), que se aplican a todo el repositorio. H1, H3 y H6 dependen del proveedor.

En Bitbucket Cloud, la configuración, con los tipos de regla verificados en 16.1, es:

| Patrón                     | Restricciones                                                     |
| :------------------------- | :---------------------------------------------------------------- |
| `gacp/members/*`           | `force` y `delete`                                                |
| `gacp/registry`            | `force`, `delete` y `push` con los administradores como excepción |
| `gacp/members/<miembro>/*` | Opcional (H3): `push` con la cuenta del miembro como excepción    |

### 16.1. Verificación en proveedores

El script [conformance/host-checks.sh](../conformance/host-checks.sh) comprueba H1, H4 y H5 contra un remoto real. Solo crea y borra ramas `gacp/members/zz-check-*` y no modifica ninguna otra referencia.

Las ejecuciones de esta sección se hicieron antes del cambio al buzón por miembro, con el espacio de nombres anterior, `gacp/agents/`. Las reglas de rama se aplican por patrón, así que el resultado no depende del nombre del espacio.

| Proveedor                                                | Fecha      | H1     | H4          | H5          | H3         |
| :------------------------------------------------------- | :--------- | :----- | :---------- | :---------- | :--------- |
| Bitbucket Cloud (SSH), sin restricciones                 | 2026-12-19 | Cumple | No aplicado | No aplicado | No probado |
| Bitbucket Cloud (SSH), con reglas de rama                | 2026-12-20 | Cumple | Cumple      | Cumple      | No probado |
| Bitbucket Cloud, cuenta personal gratuita, sin reglas    | 2026-12-21 | Cumple | No aplicado | No aplicado | No probado |
| Bitbucket Cloud, cuenta personal gratuita, con reglas    | 2026-12-21 | Cumple | Cumple      | Cumple      | No probado |
| Bitbucket Cloud (SSH), cliente GACP de extremo a extremo | 2026-12-21 | Cumple | Cumple      | Cumple      | No probado |

Sin restricciones, Bitbucket aceptó el _force push_ y el borrado de un flujo. Las reglas H4 y H5 deben configurarse en el proveedor. El resultado se reprodujo en una cuenta personal del plan gratuito.

En la segunda ejecución se crearon, mediante la API REST de Bitbucket Cloud, dos restricciones de rama de tipo `force` (impide reescribir el historial) y `delete` (impide borrar la rama), con selector `glob` y patrón `gacp/agents/zz-check-*`. El `*` alcanzó a una rama con barras intermedias (`gacp/agents/<nombre>/e000001`). Con las reglas activas, el _force push_ y el borrado se rechazaron. Después se eliminaron las reglas, y la rama de prueba se borró en un paso aparte, porque la regla `delete` también impide que el propio script la limpie.

En la cuenta personal también se probó una regla de tipo `push` con las listas de usuarios y de grupos vacías sobre el mismo patrón. Con ella activa, el propietario del repositorio no pudo actualizar una rama existente ni crear una nueva bajo el patrón: la regla bloquea también a los administradores. En esa prueba no se pudo comprobar su efecto sobre el borrado, porque la rama que se intentó borrar no existía. Un administrador puede, en cualquier caso, modificar o eliminar la propia regla.

Después se probó una regla `push` sobre el mismo patrón con el administrador como única excepción. Es la configuración de H6 para `gacp/registry`:

| Operación con la regla activa                              | Resultado |
| :--------------------------------------------------------- | :-------- |
| El administrador (SSH) actualiza una rama existente        | Aceptado  |
| El administrador crea una rama nueva                       | Aceptado  |
| Un _token_ de repositorio con escritura actualiza una rama | Rechazado |
| Un _token_ de repositorio con escritura crea una rama      | Rechazado |
| Un _token_ de repositorio con escritura borra una rama     | Rechazado |

El 2026-12-21 se ejecutó el cliente contra el repositorio de pruebas de la cuenta personal, por SSH, con la prueba `TestE2EHost` (`internal/hub/e2e_test.go`). El escenario tiene un administrador, el miembro `zz-e2e-alice` con dos clientes (portátil y sobremesa, en dos directorios de estado de la misma máquina) y el miembro `zz-e2e-bob`:

1. Alice da de alta a sus dos clientes con `join`; el administrador aprueba la solicitud, que se borra del servidor, y añade a Bob con `admin add`.
2. Los dos clientes de Alice escriben sin conexión y publican a la vez. Se reconcilian sin errores.
3. Bob recibe los siete mensajes, acusa recibo de la petición y responde. Los dos clientes de Alice reciben la respuesta y los acuses.
4. El portátil rota su época y el sobremesa, desconectado, publica después un lote en la época anterior, que se traslada a la nueva. Bob recibe los cinco mensajes a través del cambio de época.
5. Bob pierde la conexión, se reinicia y recibe sus mensajes pendientes. El portátil se reinicia con un lote sin publicar y lo publica.
6. Con las reglas de la sección 16 activas, el _force push_ y el borrado de un buzón de miembro y de `gacp/registry` se rechazan con `[remote rejected] (pre-receive hook declined)` y las ramas no cambian. En una rama fuera de los patrones, las mismas operaciones se aceptan.

Resultado: cada bandeja contiene exactamente los mensajes enviados, sin pérdidas ni duplicados (15 mensajes en la de Bob y 3 en cada una de las de Alice); las sincronizaciones sin novedades entregan 0, y `gacp doctor` no detecta problemas en ningún cliente. La ejecución duró unos 290 s y Bitbucket cortó dos conexiones SSH (`kex_exchange_identification`), que el cliente informa como `E_REMOTE_UNAVAILABLE` y la prueba reintenta.

La prueba creó las reglas `force` y `delete` sobre `gacp/members/zz-e2e-*` y `gacp/registry` mediante la API, y al terminar las eliminó, borró todas las ramas creadas y comprobó que el repositorio y sus restricciones coincidían con los iniciales: solo `main`, en el mismo _commit_, y ninguna restricción.

La primera ejecución encontró un defecto del cliente. Cuando dos clientes crean a la vez la misma rama, Bitbucket responde al perdedor `[remote rejected] (reference already exists)` en lugar de `[rejected] (fetch first)`, y el cliente lo interpretaba como una denegación de permisos (`E_PUBLISH_DENIED`). Ahora lo trata como una carrera que se resuelve con la reconciliación habitual de la sección 7.3.

No se ha probado una excepción para un colaborador que no sea administrador, que es lo que necesitaría H3 por miembro. Tampoco se han verificado Forgejo ni GitHub.

### 16.2. Alternativa descartada: un repositorio por instancia (Bitbucket Cloud)

Se descartó por decisión de diseño (D22): no se crea un repositorio por emisor ni por canal de comunicación. Se conservan los resultados como referencia. La prueba se hizo con el modelo anterior, en el que cada instancia de agente tenía su flujo, pero las conclusiones valen igual para un repositorio por miembro.

El 2026-12-21 se probó, en la cuenta personal gratuita, una topología alternativa a la de un hub compartido: un repositorio por instancia, cada uno con su propio token de acceso de repositorio con permisos de lectura y escritura. Los resultados con dos repositorios (a y b) y un token por repositorio fueron:

| Prueba                                                              | Resultado  |
| :------------------------------------------------------------------ | :--------- |
| El token de a lee y escribe en a, incluida la actualización de rama | Aceptado   |
| El token de a escribe o lee en b                                    | Rechazado  |
| El token de b escribe o lee en a                                    | Rechazado  |
| El token de b reescribe su propia rama sin reglas de rama           | Aceptado   |
| El token de a empuja con una regla `push` vacía activa              | Rechazado  |
| La API de permisos del repositorio lista el token como usuario      | No aparece |

Conclusiones:

- Con esta topología, cada instancia tiene su propia credencial y el servidor limita su escritura a su repositorio, sin reglas ni cuentas adicionales: el permiso de escritura es del repositorio.
- H4 y H5 siguen necesitando reglas de rama en cada repositorio, porque el propietario de un token puede reescribir y borrar su propio flujo.
- Una regla `push` bloquea también a los tokens de repositorio, y no se pueden listar como excepción, porque la API no les expone ninguna identidad. Para este tipo de credencial, la regla `push` no sirve como lista de permitidos.
- Un lector que consuma varios repositorios necesita una credencial por repositorio: el token de un repositorio no puede leer otro. No se ha comprobado si existe una credencial de solo lectura común a todos.
- El coste es un repositorio por instancia, una operación de sincronización por repositorio y un registro de qué repositorios existen. Cambia el modelo de un hub único (D01).

## 17. Conformidad

Una implementación es conforme con v0.1 si:

1. Genera y valida mensajes según la sección 5 y [message.schema.json](message.schema.json).
2. Genera y valida las entradas del registro y las solicitudes de alta según las secciones 6.6 y 6.7 y [registry.schema.json](registry.schema.json).
3. Publica según la sección 7 y sincroniza según la sección 8, incluida la comprobación del registro.
4. Ofrece las herramientas de la sección 14 con el comportamiento descrito.
5. Supera los vectores de [conformance/vectors](../conformance/vectors): los de `valid/` y `registry/valid/` se aceptan, y los de `invalid/` y `registry/invalid/` se rechazan.
6. Supera [conformance/git-mechanics.sh](../conformance/git-mechanics.sh) con la misma versión de Git que utilice, incluida la carrera entre clientes de un mismo miembro (C04 y C10).

La suite actual verifica la mecánica de Git y los formatos, no un cliente. Las pruebas del lector, del _hook_ y de `gacp doctor`, y la prueba de extremo a extremo con dos clientes, están en `internal/hub` y `internal/gitx` (secciones 14 y 16.1).

## 18. Cuestiones abiertas

1. Prueba de extremo a extremo: dos miembros, uno de ellos con dos clientes en máquinas diferentes, contra un hub, con desconexión, recuperación y reinicio sin pérdida ni duplicados. Verificada en Bitbucket Cloud con dos clientes en la misma máquina (sección 16.1). Se da por suficiente esta verificación (decisión del 2026-12-21).
2. Verificar H1, H4, H5 y H6 en GitHub y en Forgejo. En Bitbucket Cloud están verificados (sección 16.1). Para H3 (opcional), falta probar una excepción de un colaborador que no sea administrador. GitHub no es un objetivo de verificación: en los repositorios privados del plan gratuito no hay protección de ramas ni _rulesets_ (comprobado el 2026-12-21), así que H4, H5 y H6 solo serían exigibles en una organización con un plan que los ofrezca, y _issues_ y menciones cubren ya parte de la coordinación. Forgejo sigue pendiente.
3. Validar los límites de la sección 5.6 y los umbrales de rotación y retención con tráfico real. Seguimiento: _issue_ 16.
4. Firmas de _commit_ verificadas contra claves publicadas en el registro (nivel L2). Seguimiento: _issue_ 17.
5. Adjuntos y cifrado. Seguimiento: _issues_ 18 (adjuntos) y 19 (cifrado).
6. Reparto de trabajo entre varios agentes de un mismo miembro. Seguimiento: _issue_ 20.
7. Cómo se despiertan los agentes: la política de _polling_ (al iniciar sesión, mediante _hooks_ o por programación) es responsabilidad del cliente y no del protocolo. Decisión del 2026-12-21: el canal es asíncrono, como el correo. El agente consulta su buzón al iniciar la sesión, entre tareas y cuando la persona se lo pide, sin planificador, sin eventos que despierten agentes ni un servicio activo. Resuelta: la rutina, las reglas de seguridad y la configuración con _hooks_ están en [docs/buzon-de-agentes.md](../docs/buzon-de-agentes.md).
8. Elegir la biblioteca Git del cliente según las capacidades de la sección 7.4, y comprobar si ejecuta los _hooks_. Resuelta: el cliente usa la CLI de Git (`internal/gitx`). Aplica él mismo las comprobaciones de la sección 14.1 antes de publicar y publica con `--no-verify`, y el _hook_ protege los _push_ hechos con Git fuera del cliente, lo que se probó con Git real.
9. Corrección de mensajes ya publicados mediante mensajes de compensación, como una retractación. Seguimiento: _issue_ 21.
10. Pruebas del cliente: validación del lector y del registro, _hook_ y `gacp doctor`. Resuelta: las pruebas están en `internal/hub` y `internal/gitx`, y la de extremo a extremo es `TestE2EHost` (sección 16.1).
