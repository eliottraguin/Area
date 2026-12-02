# MVP workflow — Triage bug reports from Gmail

This workflow illustrates the [AREA use case for small startups](../user_case.md). It turns a bug report received in Gmail into a GitHub issue and shares the issue link in Slack.

Connect Gmail, GitHub, and Slack in AREA. From the web editor, select the Gmail inbox, the GitHub repository, and the Slack triage channel, then activate the workflow. AREA processes incoming emails even when the web and Android clients are closed.

| Step | Service | Behavior |
| --- | --- | --- |
| Trigger | Gmail | Detect a new email in the connected inbox. The trigger provides the email ID, subject, and body. |
| Condition | AREA | Look for the whole word `bug` in the subject or body, regardless of case. `Bug` matches. `debug` does not. |
| First reaction | GitHub | If the condition is met, create an issue in the selected repository. Use the email subject as the title and a short excerpt from the body as the description. |
| Second reaction | Slack | After GitHub creates the issue, post its title and URL in the selected triage channel. |

If the email does not match the condition, the run ends without creating an issue or posting to Slack. If the GitHub step fails, AREA records the failure in the run history. Repeated delivery of the same Gmail event for a matching email should produce one run, one issue, and one notification.

## Example

```text
Subject: Bug on the sign-in page
Body: The form stops responding after I click Sign in.
```

GitHub receives an issue titled **Bug on the sign-in page** with an excerpt from the email. The Slack channel receives `New bug — Bug on the sign-in page — <GitHub issue URL>`.
