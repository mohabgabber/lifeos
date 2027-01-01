# Working on LifeOS

- Use the single LifeOS checkout and its GitHub origin. Work on `dev` by default, including hotfixes. Make small, atomic commits and use [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/).
- For isolated features or parallel agents, branch from `dev` using `feature/<name>` or `agent/<name>`. Target only `dev` with the pull request. Delete the branch after merging, including the local branch once it is safe. Never delete `dev`, `stage` or `main`.
- Never edit or push directly to `stage` or `main`. When ready, open a same-repository `dev` → `stage` pull request. Preserve ancestry with a merge commit. Fix any failure on `dev` and repeat. GitHub Actions alone promotes the exact successful stage commit to `main` and publishes the verified release.
- Use GitHub Actions for builds, checks, signing and deployment. Never keep signing keys, deployment credentials or production data in the checkout or on the workstation. Use protected GitHub environments. Never make a production database copy for testing.
- Keep temporary work inside the ignored `.lifeos-tmp/` directory and remove it when finished. Do not create additional clones, worktrees or scattered artifacts. Preserve unrelated user work.
