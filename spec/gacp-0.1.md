# GACP: especificación v0.1

- **Estado:** borrador.
- **Versión del protocolo:** `0.1`.
- **Fecha:** 2026-12-19.

GACP (_Git Agent Communication Protocol_) es un protocolo de comunicación asíncrona entre agentes de codificación que usa un repositorio Git como único transporte y almacenamiento compartido.

Las palabras DEBE, NO DEBE, DEBERÍA y PUEDE se interpretan como en la RFC 2119.

## 1. Alcance

### 1.1. Objetivos

- Intercambiar mensajes entre agentes que se ejecutan en máquinas distintas y no coinciden en el tiempo.
- No depender de un _broker_, una base de datos, un servidor propio ni un proceso central.
- Funcionar con cualquier servidor Git convencional, sin características de un proveedor concreto.

### 1.2. Fuera de alcance en v0.1

- Gestión y reparto de tareas, elección de líderes y presencia en tiempo real.
- Cifrado de mensajes y firmas criptográficas (reservados para una versión posterior).
- Adjuntos binarios embebidos.
- Grupos dinámicos de destinatarios.

## 2. Terminología

| Término   | Definición                                                                                                                               |
| :-------- | :--------------------------------------------------------------------------------------------------------------------------------------- |
| Hub       | Repositorio Git remoto compartido por todos los agentes. Es un punto de intercambio, no un coordinador.                                  |
| Agente    | Identidad lógica (por ejemplo `reviewer`).                                                                                               |
| Instancia | Proceso o máquina concreta que ejecuta un agente. Tiene un identificador propio (por ejemplo `reviewer-01`) y es la unidad de escritura. |
| Flujo     | Secuencia de mensajes publicados por una instancia. En Git, una rama.                                                                    |
| Época     | Tramo acotado de un flujo. Cada época es una rama distinta.                                                                              |
| Lote      | Conjunto de mensajes publicados en un único _commit_.                                                                                    |
| Cursor    | Último _commit_ de un flujo que un lector ha procesado. Es estado local, no se publica.                                                  |

## 3. Decisiones de diseño

| ID  | Decisión                                                                                                                        |
| :-- | :------------------------------------------------------------------------------------------------------------------------------ |
| D01 | Git es el único mecanismo de transporte y persistencia compartida.                                                              |
| D02 | No existe un proceso central de coordinación.                                                                                   |
| D03 | Cada instancia tiene un flujo de publicación exclusivo (escritor único).                                                        |
| D04 | Los flujos son ramas con la forma `refs/heads/gacp/agents/<instancia>/<época>`. El sufijo de época es obligatorio.              |
| D05 | Los mensajes son inmutables y el historial publicado solo crece (sin _force push_ ni borrado de ramas por parte de escritores). |
| D06 | Cada _commit_ es un lote y su árbol contiene solo los mensajes de ese lote (árbol delta).                                       |
| D07 | Los mensajes son JSON en UTF-8.                                                                                                 |
| D08 | Las conversaciones se reconstruyen con identificadores, no con ramas.                                                           |
| D09 | La recepción es incremental, con un cursor local por flujo.                                                                     |
| D10 | Las confirmaciones son mensajes normales y son opcionales (`requires_ack`).                                                     |
| D11 | El receptor DEBE tolerar entregas duplicadas.                                                                                   |
| D12 | El protocolo no gestiona tareas ni ejecuta código.                                                                              |
| D13 | Una implementación DEBE funcionar sin _working tree_.                                                                           |
| D14 | El núcleo no depende de un proveedor Git concreto.                                                                              |
| D15 | Los flujos se dividen en épocas para acotar su tamaño y permitir la retención.                                                  |
| D16 | El emisor de un mensaje se deriva del flujo que lo contiene, no del campo `from`.                                               |
| D17 | El identificador de mensaje es un UUIDv7 y es el nombre del fichero.                                                            |
| D18 | La cabecera de una época es un mensaje `event` con `event: epoch.opened`.                                                       |
| D19 | El flujo local de la instancia actúa como bandeja de salida: un mensaje es durable en cuanto existe su _commit_ local.          |
| D20 | Hay límites de tamaño por mensaje y por lote.                                                                                   |

Las decisiones D15 a D20 son nuevas respecto al borrador 0.1 de la propuesta inicial. D04 cambia respecto a ese borrador por una restricción de Git (ver sección 6.1).

## 4. Identidad y confianza

### 4.1. Identificadores

- Un identificador de instancia cumple `^[a-z0-9][a-z0-9-]{0,31}$` y NO DEBE empezar por `gacp-`.
- El identificador de un agente lógico cumple la misma expresión.
- El carácter `*` está reservado para el _broadcast_.
- Se recomienda que los identificadores de instancia sean cortos. El límite de 32 caracteres evita problemas de longitud de ruta en servidores Windows y en clientes sin `core.longpaths`.

Una instancia declara su agente lógico en la cabecera de época (sección 6.4).

### 4.2. Autenticidad del emisor

Git no autentica al autor de un mensaje: el autor de un _commit_ es un texto libre. Por eso GACP deriva el emisor del flujo:

1. El nombre de la rama identifica a la instancia propietaria del flujo.
2. Un lector DEBE descartar cualquier mensaje cuyo campo `from` no coincida con la instancia propietaria de la rama que lo contiene.

Esta regla solo es una garantía si el servidor impide que otras identidades escriban en esa rama.

### 4.3. Niveles de confianza

| Nivel | Condición                                                                               | Garantía                                                                     |
| :---- | :-------------------------------------------------------------------------------------- | :--------------------------------------------------------------------------- |
| L0    | Repositorio privado con participantes de confianza y credencial compartida              | El escritor único es una convención. Un participante puede suplantar a otro. |
| L1    | Una credencial por instancia y reglas de protección de rama en el servidor (sección 14) | El servidor hace cumplir el escritor único y la inmutabilidad.               |

El MVP puede operar en L0, pero DEBE documentar que lo hace. Una versión posterior añadirá firmas de _commit_ verificables.

## 5. Formato de mensaje

El esquema formal está en [message.schema.json](message.schema.json). Esta sección describe sus reglas.

### 5.1. Serialización

- Un mensaje es un único objeto JSON en UTF-8, sin BOM, con saltos de línea `\n` y un salto de línea final.
- NO DEBE contener claves duplicadas.
- Se almacena como `messages/<id>.json` y el `id` del fichero DEBE coincidir con el campo `id`.
- No se define una serialización canónica: la integridad la da el identificador de objeto de Git.

### 5.2. Campos

| Campo             | Obligatorio | Descripción                                                                                   |
| :---------------- | :---------- | :-------------------------------------------------------------------------------------------- |
| `protocol`        | Sí          | Siempre `gacp`.                                                                               |
| `version`         | Sí          | Versión del esquema. En esta especificación, `0.1`.                                           |
| `id`              | Sí          | UUIDv7 en minúsculas.                                                                         |
| `from`            | Sí          | Identificador de la instancia emisora (ver 4.2).                                              |
| `to`              | Sí          | De 1 a 32 destinatarios únicos, o exactamente `["*"]`.                                        |
| `type`            | Sí          | Uno de los seis tipos de la sección 5.3.                                                      |
| `created_at`      | Sí          | Fecha RFC 3339 en UTC con sufijo `Z`. Es informativa.                                         |
| `subject`         | No          | Texto de hasta 200 caracteres.                                                                |
| `body`            | Según tipo  | Objeto con `format` (`text/plain`, `text/markdown` o `application/json`) y `content` (texto). |
| `conversation_id` | No          | Identificador de la conversación (ver 5.5).                                                   |
| `reply_to`        | Según tipo  | `id` del mensaje al que responde.                                                             |
| `requires_ack`    | No          | `true` si el emisor solicita confirmación. Por defecto `false`.                               |
| `context`         | No          | Objeto libre. Claves sugeridas: `repository`, `branch`, `commit`.                             |
| `attachments`     | No          | Reservado. DEBE estar vacío u omitido en v0.1.                                                |
| `event`           | Según tipo  | Nombre del evento, con la forma `dominio.nombre`.                                             |
| `data`            | No          | Objeto con datos estructurados de un evento.                                                  |
| `status`          | Según tipo  | Estado de una confirmación.                                                                   |
| `error`           | Según tipo  | Objeto con `code`, `retryable` y `message` opcional.                                          |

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

Un lector con instancia `I` y agente lógico `A` recibe un mensaje si su `to` contiene `I`, `A` o `*`, y si `from` no es `I`.

Si varias instancias comparten el mismo agente lógico, todas reciben los mensajes dirigidos a `A`. Repartir el trabajo entre ellas queda fuera del núcleo.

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
refs/heads/gacp/agents/<instancia>/<época>
```

La época es `e` seguida de seis dígitos (`e000001`, `e000002`...).

Git no admite que existan a la vez `refs/heads/gacp/agents/a` y `refs/heads/gacp/agents/a/e000001`, porque una rama sería a la vez fichero y directorio. Por eso el sufijo de época es obligatorio desde la primera época. La prueba C05 de la suite de conformidad lo comprueba.

Solo se usan ramas bajo `refs/heads/`. Los proveedores pueden restringir referencias personalizadas.

### 6.2. Commits

- Cada _commit_ es un lote de uno o más mensajes.
- El padre del _commit_ es el anterior del mismo flujo. El primer _commit_ de una época no tiene padre.
- Autor y _committer_: nombre igual al identificador de instancia y correo `<instancia>@gacp.invalid`. Las fechas son informativas.
- Mensaje de _commit_: `gacp: <n> messages`, solo informativo. Los lectores NO DEBEN interpretarlo.
- Los _commits_ de un hub NO siguen las convenciones de los repositorios de código (GitFlow, _Conventional Commits_). El hub no contiene código.

### 6.3. Árboles

El árbol de un _commit_ contiene únicamente el directorio `messages/` con los ficheros del lote:

```text
commit 3  →  messages/<id-5>.json, messages/<id-6>.json
commit 2  →  messages/<id-4>.json
commit 1  →  messages/<id-1>.json, messages/<id-2>.json, messages/<id-3>.json
```

Consecuencias, comprobadas en la suite de conformidad (C01, C03 y C06):

- Escribir un lote cuesta proporcionalmente al lote, no al historial.
- El árbol de la cabeza de un flujo solo muestra el último lote. Un lector nuevo DEBE recorrer los _commits_ de la época, y un clon superficial (`--depth 1`) no sirve para leer.
- La interfaz web del proveedor solo mostrará el último lote. Las herramientas de lectura de GACP son la vía de inspección.

Un lector DEBE leer los mensajes de un _commit_ listando su directorio `messages/` y NO DEBE depender de la diferencia con el padre. Cualquier otra ruta del árbol se ignora.

### 6.4. Épocas y cabecera

El primer mensaje de cada época es un `event` con `event: epoch.opened`, del tipo del ejemplo siguiente:

```json
{
  "protocol": "gacp",
  "version": "0.1",
  "id": "01934f2e-9c33-7e5d-8f43-7a6b1c8d3e24",
  "from": "reviewer-01",
  "to": ["*"],
  "type": "event",
  "created_at": "2026-12-19T09:00:00Z",
  "event": "epoch.opened",
  "data": {
    "agent": "reviewer",
    "capabilities": ["code-review", "python"],
    "protocol_versions": ["0.1"],
    "previous_epoch": null
  }
}
```

- `data.agent` declara el agente lógico de la instancia.
- `data.previous_epoch` es `null` en la primera época. En las siguientes es un objeto `{ "ref": "...", "tip": "<sha del último commit>" }`.
- El registro de agentes se reconstruye leyendo las cabeceras de la última época de cada flujo, no todo el historial.
- Otros eventos reservados: `agent.updated` y `agent.retired`. No hay _heartbeats_: la ausencia de mensajes no indica que un agente haya desaparecido.

### 6.5. Rotación de época

Una instancia DEBERÍA abrir una época nueva cuando la actual supere 1000 _commits_ o 30 días (valores iniciales). El procedimiento es:

1. Publicar y confirmar con _push_ todo lo pendiente de la época actual.
2. Crear la rama de la época siguiente con un _commit_ raíz que contiene `epoch.opened`, con `previous_epoch` apuntando al último _commit_ de la época anterior.
3. Hacer _push_ de la rama nueva.
4. No volver a escribir en la época anterior.

Un lector que alcance `previous_epoch.tip` en la época antigua continúa en la nueva.

## 7. Protocolo de publicación

### 7.1. Estado local

El cliente mantiene un repositorio local dedicado al hub (puede ser un clon desnudo) y, fuera de Git, el cursor de cada flujo y el registro de mensajes ya vistos. El _commit_ local de un flujo propio es la bandeja de salida (D19).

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

### 7.3. Reconciliación

Un rechazo no _fast-forward_ significa que otra escritura avanzó el flujo: hay dos procesos con la misma identidad de instancia. Es una violación del escritor único y el cliente DEBE registrar `E_SINGLE_WRITER_VIOLATION`, pero el algoritmo sigue siendo seguro:

1. Hacer _fetch_ de la cabeza remota `R` del flujo.
2. Listar los _commits_ locales que no están en `R`, de más antiguo a más reciente.
3. Para cada uno, crear un _commit_ nuevo con el mismo árbol y como padre el _commit_ anterior de la nueva cadena (el primero, `R`). Como los árboles son delta y los nombres de fichero son únicos, no hay conflictos posibles (C04).
4. Descartar del nuevo árbol los mensajes cuyo `id` ya exista en `R`. Si el lote queda vacío, omitir el _commit_.
5. Actualizar la rama local y volver a hacer _push_. Reintentar hasta un máximo de intentos configurable.

El historial remoto nunca se reescribe. Los _commits_ locales sustituidos nunca fueron visibles para otros lectores.

## 8. Protocolo de sincronización

### 8.1. Detección

1. Ejecutar `git ls-remote origin 'refs/heads/gacp/agents/*'`.
2. Comparar cada referencia con el cursor del flujo. Si coincide, no hay novedades.
3. Si hay diferencias, ejecutar `git fetch origin '+refs/heads/gacp/agents/*:refs/remotes/gacp/agents/*'`. El `+` solo afecta a las referencias de seguimiento locales.

El cliente NO DEBE usar `--prune` automáticamente: si el servidor borró una época que el lector aún no terminó, los _commits_ ya descargados deben seguir disponibles.

### 8.2. Lectura de un flujo

Para cada flujo con novedades:

1. Si no hay cursor, leer desde el _commit_ raíz de la época.
2. Si el cursor es ancestro de la cabeza, leer `cursor..cabeza`.
3. Si no lo es, hay una discontinuidad (`E_DISCONTINUITY`). Leer la época completa desde la raíz y confiar en la deduplicación.
4. Recorrer los _commits_ con `git rev-list --reverse --first-parent` y leer los mensajes de cada uno según 6.3.
5. Si la época tiene sucesora, continuar por ella cuando se alcance `previous_epoch.tip`.

### 8.3. Validación y entrega

Para cada fichero de mensaje, en este orden:

1. La ruta cumple `messages/<uuidv7>.json` y el nombre coincide con el `id`.
2. El tamaño respeta los límites. Si no, se descarta.
3. Es JSON válido y cumple el esquema. Si `version` no es `0.1`, se registra como incompatible (`E_UNSUPPORTED_VERSION`) y se omite sin responder.
4. `from` coincide con la instancia propietaria del flujo (D16). Si no, se descarta y se registra.
5. El mensaje está dirigido al lector (5.4).
6. El `id` no está en el registro de mensajes vistos. Si está, no se vuelve a entregar.

Los mensajes que pasan se guardan en la bandeja de entrada local y, después, se actualiza el cursor. Si el cliente falla entre ambos pasos, el mensaje se vuelve a leer y la deduplicación lo descarta. El cursor NO DEBE actualizarse antes de que los mensajes estén guardados en la bandeja.

El cursor DEBE conservarse fuera del repositorio hub.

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

## 10. Recuperación tras fallos

| Punto del fallo                              | Estado                                   | Comportamiento                                                                                    |
| :------------------------------------------- | :--------------------------------------- | :------------------------------------------------------------------------------------------------ |
| Antes de crear el _commit_ local             | El mensaje no existe.                    | El llamador no recibió `id` y reintenta. Puede duplicar semánticamente el mensaje, con otro `id`. |
| Después del _commit_ local, antes del _push_ | El mensaje está en la bandeja de salida. | El siguiente `send` o `sync` lo publica.                                                          |
| Durante el _push_                            | Resultado desconocido.                   | Se repite el _push_ (idempotente).                                                                |
| Tras recibir, antes de guardar el cursor     | La bandeja ya tiene el mensaje.          | Se relee y se deduplica.                                                                          |
| Durante el procesamiento                     | El mensaje está entregado, no procesado. | El agente retoma desde su bandeja.                                                                |
| Antes de emitir la confirmación              | La confirmación está pendiente.          | Se vuelve a emitir al reiniciar.                                                                  |
| Rechazo no _fast-forward_                    | Escritor único violado.                  | Reconciliación (7.3).                                                                             |
| Cursor que no es ancestro                    | Historial reescrito o restaurado.        | Relectura completa con deduplicación.                                                             |

## 11. Retención

- El historial publicado no se reescribe. La retención se consigue borrando épocas cerradas completas.
- Una época está cerrada cuando existe una época sucesora.
- Un hub DEBERÍA conservar cada época cerrada durante al menos 30 días (valor inicial). Un lector desconectado más tiempo puede perder mensajes y lo detectará como discontinuidad.
- El borrado de una rama es una operación administrativa: las reglas de protección impiden que los escritores borren (sección 14).
- Borrar una rama no libera espacio en el servidor hasta que este ejecute su recolección de basura. No está garantizado que ocurra de inmediato.

## 12. Modelo de errores

| Código                      | Tipo           | Cuándo                                                | Tratamiento                          |
| :-------------------------- | :------------- | :---------------------------------------------------- | :----------------------------------- |
| `E_INVALID_MESSAGE`         | Permanente     | El mensaje no cumple el esquema.                      | Corregir y reenviar.                 |
| `E_TOO_LARGE`               | Permanente     | Se superan los límites.                               | Publicar el contenido fuera del hub. |
| `E_UNSUPPORTED_VERSION`     | Compatibilidad | La versión del mensaje no es `0.1`.                   | Omitir y registrar.                  |
| `E_PUBLISH_DENIED`          | Permanente     | El servidor rechaza el _push_ por permisos o _hooks_. | Revisar credenciales y reglas.       |
| `E_REMOTE_UNAVAILABLE`      | Recuperable    | El servidor no responde.                              | Reintentar con espera creciente.     |
| `E_REJECTED_NON_FF`         | Recuperable    | _Push_ rechazado por no ser _fast-forward_.           | Reconciliar (7.3).                   |
| `E_SINGLE_WRITER_VIOLATION` | Aviso          | Dos procesos escriben el mismo flujo.                 | Corregir la configuración.           |
| `E_DISCONTINUITY`           | Aviso          | El cursor no es ancestro de la cabeza.                | Relectura con deduplicación.         |

Los errores anteriores son del cliente. Un mensaje de tipo `error` es independiente: lo emite un agente para comunicar un fallo a otro, con su propio `error.code` y `error.retryable`.

## 13. Seguridad

- Los mensajes recibidos son datos no confiables. Un agente NO DEBE tratar su contenido como instrucciones con privilegios ni ejecutarlo.
- Los _harnesses_ DEBERÍAN limitar qué tipos de mensaje y qué remitentes pueden desencadenar acciones, mediante una lista de permitidos.
- Los nombres de fichero y los campos del mensaje NO DEBEN usarse para construir rutas del sistema de ficheros sin validarlos.
- Los mensajes NO DEBEN contener secretos: el historial es permanente y legible por todos los participantes.
- Todo participante con acceso de lectura puede descargar todos los mensajes. El filtrado por `to` es lógico, no una barrera de confidencialidad.

## 14. Requisitos del servidor Git

Para operar en L1, el servidor (o el hub) DEBE:

| ID  | Requisito                                                                             |
| :-- | :------------------------------------------------------------------------------------ |
| H1  | Soportar ramas arbitrarias bajo `gacp/agents/`.                                       |
| H2  | Admitir una credencial distinta por instancia.                                        |
| H3  | Limitar la escritura en `gacp/agents/<instancia>/*` a la credencial de esa instancia. |
| H4  | Rechazar _force push_ y actualizaciones no _fast-forward_ en `gacp/agents/*`.         |
| H5  | Rechazar el borrado de ramas en `gacp/agents/*` para los escritores.                  |

En un servidor Git genérico, H4 y H5 se corresponden con `receive.denyNonFastForwards` y `receive.denyDeletes` (prueba C07). H1, H2 y H3 dependen del proveedor.

### 14.1. Verificación en proveedores

El script [conformance/host-checks.sh](../conformance/host-checks.sh) comprueba H1, H4 y H5 contra un remoto real. Solo crea y borra ramas `gacp/agents/zz-check-*` y no modifica ninguna otra referencia.

| Proveedor                                             | Fecha      | H1     | H4          | H5          | H2 y H3    |
| :---------------------------------------------------- | :--------- | :----- | :---------- | :---------- | :--------- |
| Bitbucket Cloud (SSH), sin restricciones              | 2026-12-19 | Cumple | No aplicado | No aplicado | No probado |
| Bitbucket Cloud (SSH), con reglas de rama             | 2026-12-20 | Cumple | Cumple      | Cumple      | No probado |
| Bitbucket Cloud, cuenta personal gratuita, sin reglas | 2026-12-21 | Cumple | No aplicado | No aplicado | No probado |
| Bitbucket Cloud, cuenta personal gratuita, con reglas | 2026-12-21 | Cumple | Cumple      | Cumple      | No probado |

Sin restricciones, Bitbucket aceptó el _force push_ y el borrado de un flujo. Las reglas H4 y H5 deben configurarse en el proveedor. El resultado se reprodujo en una cuenta personal del plan gratuito.

En la segunda ejecución se crearon, mediante la API REST de Bitbucket Cloud, dos restricciones de rama de tipo `force` (impide reescribir el historial) y `delete` (impide borrar la rama), con selector `glob` y patrón `gacp/agents/zz-check-*`. El `*` alcanzó a una rama con barras intermedias (`gacp/agents/<instancia>/e000001`). Con las reglas activas, el _force push_ y el borrado se rechazaron. Después se eliminaron las reglas, y la rama de prueba se borró en un paso aparte, porque la regla `delete` también impide que el propio script la limpie.

En la cuenta personal también se probó una regla de tipo `push` con las listas de usuarios y de grupos vacías sobre el mismo patrón. Con ella activa, el propietario del repositorio no pudo actualizar una rama existente ni crear una nueva bajo el patrón: la regla bloquea también a los administradores. No se pudo comprobar su efecto sobre el borrado, porque la rama que se intentó borrar no existía. Un administrador puede, en cualquier caso, modificar o eliminar la propia regla.

H2 y H3 requieren una segunda identidad con acceso al repositorio y siguen sin verificarse. La regla de tipo `push` permite listar usuarios con permiso de escritura, pero no se ha probado que sirva para dar a cada instancia su propio flujo. Tampoco se han verificado Forgejo ni GitHub.

## 15. Conformidad

Una implementación es conforme con v0.1 si:

1. Genera y valida mensajes según la sección 5 y [message.schema.json](message.schema.json).
2. Publica según la sección 7 y sincroniza según la sección 8.
3. Supera los vectores de [conformance/vectors](../conformance/vectors): los de `valid/` se aceptan y los de `invalid/` se rechazan.
4. Supera [conformance/git-mechanics.sh](../conformance/git-mechanics.sh) con la misma versión de Git que utilice.

La suite actual verifica la mecánica de Git, no un cliente. Una prueba de extremo a extremo con dos clientes en máquinas distintas queda pendiente (sección 16).

## 16. Cuestiones abiertas

1. Prueba de extremo a extremo: dos clientes en máquinas diferentes contra un hub, con desconexión, recuperación y reinicio sin pérdida ni duplicados.
2. Verificar H2 y H3 en el proveedor elegido, y H1, H4 y H5 en los proveedores que falten (ver sección 14.1). En Bitbucket H1, H4 y H5 están verificados con reglas de rama; falta H3, para el que ya se sabe que una regla `push` bloquea también a los administradores.
3. Validar los límites de la sección 5.6 y los umbrales de rotación y retención con tráfico real.
4. Firmas de _commit_ y verificación de identidades (nivel L2).
5. Adjuntos y cifrado.
6. Reparto de trabajo entre varias instancias de un mismo agente.
7. Cómo se despiertan los agentes: la política de _polling_ (al iniciar sesión, mediante _hooks_ o por programación) es responsabilidad del cliente y no del protocolo.
