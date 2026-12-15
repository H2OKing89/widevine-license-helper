# Self-hosted Renovate

The Renovate configuration opens dependency-update merge requests; it does not
merge them. Its pipeline job is prepared but disabled until an administrator
sets up a token and a schedule. It runs only on a scheduled pipeline for the
protected default branch when `RENOVATE_SCHEDULE=true`. It fails if its protected
`RENOVATE_TOKEN` is missing, and processes this project only.

## Setup

1. Create a project access token for this project with the Developer role and
   the `api` scope. Keep its expiry and owner recorded so it can be rotated.
   A dedicated bot account with the same minimum project access is another
   option. Do not allow the bot to push or merge to the protected default
   branch; maintainers review and merge its requests.
2. In GitLab project CI/CD variables, store the token as `RENOVATE_TOKEN` with
   **masked** and **protected** enabled and environment scope `renovate`.
   Never commit it or pass it on the command line. Restrict who can change
   the default branch and runner configuration, and review CI changes before
   merging; jobs that declare that environment can access the token.
3. A daily schedule has been prepared for the protected default branch with
   `RENOVATE_SCHEDULE=true`. Activate it after the token is configured. Keep
   the token in the protected project variable, not in the schedule.
4. Start a scheduled run and inspect its log and dependency dashboard. Confirm
   it opens a merge request in this project and that the standard checks and
   review protections apply. A dry run can be selected for initial evaluation
   with schedule variable `RENOVATE_DRY_RUN=full`; remove it when ready for
   merge requests. The prepared schedule remains inactive until enabled.

The job uses the versioned Renovate container and dynamic tool installation;
it requires network access to the GitLab API and dependency registries. It
does not require privileged containers or a Docker socket. It may need an
optional, separately scoped GitHub token for higher public API rate limits;
do not reuse the GitLab project token for that purpose. Renew the Renovate
image and token as part of normal maintenance.
