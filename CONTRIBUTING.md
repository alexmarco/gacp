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

## Excepciones a la política estándar

Estas diferencias con la política estándar de repositorios son deliberadas. Cuando el repositorio adopte el estándar, se elimina la fila.

| Tema                             | En este repositorio                                 | Motivo                                                                                        | Acordado   |
| :------------------------------- | :-------------------------------------------------- | :-------------------------------------------------------------------------------------------- | :--------- |
| Protección de `main` y `develop` | Sin protección en GitHub. Se respeta por convención | GitHub no ofrece protección de ramas ni _rulesets_ en repositorios privados del plan gratuito | 2026-12-21 |
| CI, Release Please y Dependabot  | Aún no configurados                                 | No existe código todavía. Se plantearán con la primera versión del cliente                    | 2026-12-21 |
