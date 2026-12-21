# Cómo contribuir

Las contribuciones a GACP se hacen con _pull requests_ en GitHub. El trabajo pendiente se organiza en _issues_ y _milestones_.

## Ramas y _pull requests_

El proyecto sigue GitFlow. `main` contiene las versiones publicadas y `develop` es la rama de integración.

1. Crea una rama desde `develop`: `feature/<descripción-corta>` o `bugfix/<descripción-corta>`.

   ```bash
   git fetch origin
   git switch -c feature/<descripción-corta> origin/develop
   ```

2. Abre el _pull request_ contra `develop` y enlaza el _issue_ que resuelve (`Closes #<n>`).
3. Titula el _pull request_ según [Conventional Commits](https://www.conventionalcommits.org/), por ejemplo `feat(cli): add send command`. Se fusiona con _squash_, así que su título se convierte en el mensaje del _commit_.
4. Mantén cada _pull request_ centrado en un cambio y añade o actualiza las pruebas cuando cambie el comportamiento.
5. No hagas _commits_ directos en `main` ni en `develop`, y nunca reescribas su historial.

No incluyas credenciales, _tokens_, ficheros `.env` ni datos personales.

Los títulos de _pull request_, los mensajes de _commit_, el código y sus comentarios se escriben en inglés. La documentación funcional, como la especificación y este documento, se escribe en español.

## Métodos de fusión

| _Pull request_                      | Título                               | Método         | Borrar la rama de origen |
| :---------------------------------- | :----------------------------------- | :------------- | :----------------------- |
| `feature/*`, `bugfix/*` → `develop` | Conventional Commit                  | _Squash_       | Sí                       |
| `develop` → `main` (promoción)      | `chore: promote develop to main`     | _Merge commit_ | Nunca                    |
| `hotfix/*` → `main`                 | `fix: ...`                           | _Squash_       | Sí                       |
| `main` → `develop` (resincronizar)  | `chore: sync main back into develop` | _Squash_       | Sí                       |

Las correcciones urgentes salen de `main` en una rama `hotfix/<descripción-corta>`. Después de fusionarlas, `main` se vuelve a integrar en `develop`.

El repositorio no permite _rebase merge_ y no borra ramas automáticamente al fusionar, para que una promoción no borre `develop`.

## Publicar una versión

Las versiones se publican desde `main` con una etiqueta [SemVer](https://semver.org/lang/es/) `vX.Y.Z`. Una versión anterior a `1.0.0`, o con sufijo como `v1.0.0-rc.1`, se publica como _pre-release_.

1. Promociona `develop` a `main` y espera a que el CI de `main` termine en verde.
2. Etiqueta el último _commit_ de `main` y sube la etiqueta:

   ```bash
   git switch main && git pull --ff-only origin main
   git tag -a vX.Y.Z -m "vX.Y.Z"
   git push origin vX.Y.Z
   ```

3. El flujo `release.yml` comprueba la etiqueta y que esté en `main`, ejecuta las pruebas, compila el cliente para Linux, macOS y Windows (`amd64` y `arm64`), comprueba los archivos (las sumas, el permiso de ejecución y que ningún binario salga de un árbol de trabajo modificado) y publica la _release_ con las notas generadas y el fichero `SHA256SUMS`.
4. Comprueba la _release_: descarga un archivo y el fichero de sumas con `gh release download vX.Y.Z -R alexmarco/gacp`, verifica con `sha256sum -c SHA256SUMS --ignore-missing` y ejecuta `gacp version`, que debe informar de la versión y no llevar `+modified`. Indica siempre la etiqueta: mientras todas las versiones sean _pre-release_, `gh release download` sin ella no encuentra ninguna.

Los archivos se construyen con `scripts/package-release.sh <versión> <directorio>`, que también sirve para probarlos en local. La versión no lleva la `v` inicial.

Una versión ya publicada no se reutiliza ni se mueve su etiqueta: si tiene un error, se publica la siguiente. Si el flujo falla antes de crear la _release_, se puede borrar la etiqueta del remoto y volver a subirla cuando se corrija la causa.

## Excepciones a la política estándar

Estas diferencias con la política estándar de repositorios son deliberadas. Cuando el repositorio adopte el estándar, se elimina la fila.

| Tema                             | En este repositorio                                                     | Motivo                                                                                                                                               | Acordado   |
| :------------------------------- | :---------------------------------------------------------------------- | :--------------------------------------------------------------------------------------------------------------------------------------------------- | :--------- |
| Protección de `main` y `develop` | Sin protección en GitHub. Se respeta por convención                     | GitHub no ofrece protección de ramas ni _rulesets_ en repositorios privados del plan gratuito                                                        | 2026-12-21 |
| Release Please                   | No se usa. Las versiones se publican con una etiqueta y notas generadas | Una sola persona y pocas versiones: evita el _pull request_ de versión y el de resincronización. Se reconsidera si las versiones se hacen frecuentes | 2026-12-21 |
| Dependabot                       | Aún no configurado                                                      | Se plantea aparte de la primera versión                                                                                                              | 2026-12-21 |
