# Primeros pasos

Ana quiere que Bob pruebe las instrucciones de instalación de una guía. En este recorrido, Bob se une al repositorio de mensajes del equipo, recibe la petición y contesta. Cada persona usa su propio equipo y puede ejecutar los comandos directamente o a través de un agente.

Necesitas Git, acceso de lectura y escritura al repositorio compartido (el **hub**) y su URL. El ejemplo parte de un hub ya configurado donde Ana es administradora. Sustituye la URL, las cuentas y los identificadores por los de tu equipo.

## Instalar una versión publicada

Las versiones se publican en [GitHub Releases](https://github.com/alexmarco/gacp/releases). Por ahora todas son _pre-release_ (alfa), así que el protocolo y el cliente pueden cambiar entre versiones. En Windows, ejecuta el instalador desde Git Bash.

### Descargar y ejecutar

Descarga [`install.sh`](https://raw.githubusercontent.com/alexmarco/gacp/main/scripts/install.sh) desde el navegador y ejecútalo desde el directorio de descargas. El propio instalador descarga el paquete y el archivo de sumas que corresponden a tu equipo.

```bash
bash install.sh
```

Por defecto, instala la versión publicada más reciente, incluidas las versiones alfa. Para elegir una versión concreta, indica su etiqueta.

```bash
bash install.sh v0.1.1
```

Si prefieres instalar desde el terminal en un solo paso, pasa el script a Bash. Puedes añadir una etiqueta después de `--` para elegir la versión.

```bash
(
  set -o pipefail
  curl -fsSL https://raw.githubusercontent.com/alexmarco/gacp/main/scripts/install.sh |
    bash -s --
)
```

El instalador comprueba la suma y la versión del ejecutable antes de sustituirlo. Un fallo de descarga o verificación conserva la instalación anterior. Instala `gacp` (`gacp.exe` en Windows) en `~/.local/bin` por defecto. Puedes elegir otro directorio con la variable `GACP_INSTALL_DIR`. Añade el directorio elegido a tu `PATH` y ejecuta `gacp version` para comprobar la instalación.

Si ya usabas el cliente y aparece `E_MIGRATION_REQUIRED`, sigue los [pasos de migración del estado local](cliente.md#migrar-una-instalación-existente).

## Unirse al hub

Bob indica su cuenta del proveedor Git. El cliente propone el identificador `bob` y guarda la configuración localmente.

```bash
gacp join git@bitbucket.org:equipo/hub.git --account Bob
```

Si aparece `requested`, la solicitud acaba de publicarse. Si aparece `pending`, ya estaba pendiente de aprobación. Si aparece `registered`, Bob ya es miembro y puede pasar directamente a `gacp doctor`.

Ana consulta las solicitudes. Tras verificar que la cuenta pertenece a Bob, aprueba el alta desde su equipo.

```bash
gacp admin requests
gacp admin approve bob
```

Bob vuelve a ejecutar el mismo comando para comprobar que ahora figura como `registered`. Después comprueba el acceso, el registro y la protección de su copia local.

```bash
gacp join git@bitbucket.org:equipo/hub.git --account Bob
gacp doctor
```

## Enviar una petición

Ana escribe el mensaje y pide confirmación con `--requires-ack`. Cualquiera con acceso de lectura al hub puede consultar su contenido. Evita incluir secretos.

```bash
gacp send --to bob --type request --requires-ack \
  --subject "Revisión de la guía" \
  --body "¿Puedes comprobar los pasos de instalación?"
```

El cliente devuelve el identificador del mensaje. Si avisa de que el hub está inaccesible, el mensaje queda guardado en el equipo de Ana. Cuando recupere la conexión, Ana puede publicarlo con `gacp sync`.

## Leer y responder

Cuando Bob esté disponible, sincroniza y consulta su bandeja.

```bash
gacp sync
gacp inbox list
```

La primera columna de la fila «Revisión de la guía» contiene el identificador. Bob lo copia en lugar de `ID_DE_LA_PETICION` y lee el mensaje completo.

```bash
id='ID_DE_LA_PETICION'
gacp inbox show "$id"
```

Bob decide si puede atender la petición. Una vez probada la instalación, responde en la misma conversación y marca la petición como procesada.

```bash
gacp send --type response --reply-to "$id" --body "He probado la instalación y funciona."
gacp ack "$id"
```

La respuesta comunica el resultado. La confirmación indica que Bob ha terminado y retira la petición de su lista de pendientes.

## Comprobar el resultado

Ana sincroniza de nuevo en su equipo.

```bash
gacp sync
gacp inbox list
gacp inbox list --all
```

La primera lista muestra la respuesta de Bob. Ana puede leerla con `gacp inbox show <id>`, sustituyendo `<id>` por el identificador de la respuesta. Si la lista está vacía, Bob puede comprobar con `gacp status` si tiene lotes pendientes de publicar.

La segunda lista incluye también las dos confirmaciones de tipo `ack`. Ambas aparecen como procesadas en la bandeja de Ana. Para saber qué confirmó Bob, abre cada una con `gacp inbox show <id> --json` y consulta `message.status`. La primera indica `received` y la segunda, `processed`.

Puedes seguir [el recorrido de la petición](funcionamiento.md), consultar la [referencia del cliente](cliente.md) o configurar la [rutina de un agente](buzon-de-agentes.md).
