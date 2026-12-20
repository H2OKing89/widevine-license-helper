# Self-hosted Renovate

The Renovate configuration opens dependency-update merge requests; it does not
merge them. The schedule has been active since December 20, 2026 and runs
daily at 03:17 America/Chicago; open updates are listed on the
[Dependency Dashboard](https://gitlab.qking.dev/H2OKing/widevine-license-helper/-/issues/1).
To pause it, deactivate the schedule. The job runs only on a scheduled pipeline for the
protected default branch when `RENOVATE_SCHEDULE=true`. It fails if its protected
`RENOVATE_TOKEN` is missing, and processes this project only.

## Setup

1. The prepared project access token has the Developer role and `api` scope,
   and expires March 15, 2027. Track and rotate it before expiration.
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
   merge requests. The first runs used a dry run, then opened merge requests.

The job uses the versioned Renovate container and dynamic tool installation;
it requires network access to the GitLab API and dependency registries. It
does not require privileged containers or a Docker socket. It may need an
optional, separately scoped GitHub token for higher public API rate limits
(here `RENOVATE_GITHUB_COM_TOKEN`, protected, masked and scoped to `renovate`);
do not reuse the GitLab project token for that purpose. Renew the Renovate
image and token as part of normal maintenance.
