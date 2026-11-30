# Dependency scanning (SEC-DEPS)

## What runs, and when

| Scope | Tool | Blocking threshold | When |
| --- | --- | --- | --- |
| Server (Go) | `govulncheck` | any vulnerability **reachable** from our code | every pull request and push to `main`, and daily |
| Web, mobile, shared packages | `pnpm audit` | **high** and **critical** | every pull request and push to `main`, and daily |
| `area-server` and `area-web` images | Trivy v0.76.2 | **high** and **critical** with a fix available | every pull request and push to `main` (before publishing), and daily on the image tagged `main` |
| Secrets | gitleaks | any finding | pre-commit hook, and full history in CI |

`govulncheck` blocks whatever the severity because it only reports vulnerable
functions that our call graph actually reaches: a finding is real by
construction. Below the threshold, findings stay visible in the job summary
(`pnpm audit` prints every severity) but do not block.

## Where the current report is

- Latest run of the **Security scan** workflow (Actions tab): the job
  summaries hold the full `govulncheck`, `pnpm audit` and Trivy reports.
- Dependabot alerts (Security tab), once enabled in the repository settings.

## How a newly disclosed vulnerability reaches us

1. The **Security scan** workflow runs every day at 05:17 UTC on `main`, even
   when nobody pushes. If a new advisory crosses the threshold, it fails and
   opens (or comments on) an issue labelled `security`.
2. Dependabot alerts and security update pull requests notify the repository
   watchers as soon as GitHub publishes the advisory.
3. The next pull request fails on the same check, so nobody can merge until
   the finding is fixed or accepted.

## Accepting a finding

A finding is accepted only when it cannot be fixed yet (no patched version)
or does not apply to how we use the dependency. Record it here **and** in the
tool's ignore list, with an expiry date so it is reviewed.

| Id | Package | Severity | Rationale | Compensating measure | Accepted by | Expires |
| --- | --- | --- | --- | --- | --- | --- |
| _none yet_ | | | | | | |

Ignore lists, read by CI and by local runs alike:

- images: `.trivyignore`, one `CVE-… exp:YYYY-MM-DD` per line;
- JavaScript: `pnpm-workspace.yaml`, so `pnpm audit` ignores it everywhere:

  ```yaml
  auditConfig:
    ignoreGhsas:
      - GHSA-xxxx-xxxx-xxxx # rationale in docs/security/dependency-scanning.md
  ```

`govulncheck` has no ignore list on purpose: a reachable vulnerability must be
fixed.
