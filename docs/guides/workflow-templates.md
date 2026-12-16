# Workflow templates

A user can share a workflow as a file. Another user imports it and runs it with
their own subscriptions.

In the web client, **Export** is on each workflow of the list, and **Import a
workflow** is above it. The file opens in the workflow editor, which marks what
is left to fill and lists the services to connect. The API offers
`GET /workflows/{workflow_id}/export` and `POST /workflows/import`.

## Format

A UTF-8 JSON object. This is version 1.

```json
{
  "format": "area.workflow-template",
  "version": 1,
  "services": ["gmail", "slack"],
  "inputs": [{ "node_id": "notify", "name": "channel" }],
  "workflow": {
    "name": "Bug mails to Slack",
    "trigger": { "id": "mail", "service_id": "gmail", "capability_id": "message.received", "parameters": {} },
    "reactions": [
      { "id": "notify", "service_id": "slack", "capability_id": "message.post",
        "parameters": { "message": "{{ mail.subject }}" } }
    ]
  },
  "checksum": "sha256:…"
}
```

| Field | Content |
| --- | --- |
| `format` | Always `area.workflow-template`. |
| `version` | Version of this format, an integer. |
| `services` | The services of the nodes, sorted. The importer must be subscribed to each. |
| `inputs` | The parameters left out of `workflow`, for the importer to fill. |
| `workflow` | The `WorkflowDraft` of the API: name, trigger, reactions, condition and mappings. |
| `checksum` | `sha256:` followed by the SHA-256, in hexadecimal, of the object without this field, written as JSON with sorted keys and no space. |

## What the file holds

It holds no credential, no identifier of an account, a connection or a
workflow, and no run data.

Parameters that name something of the owner's account are left out and listed
in `inputs`: the GitHub `repository` and the Slack `channel`. A parameter that
is only a reference, such as `{{ issue.repository }}`, stays. A connector marks
such a parameter with `AccountBound` in its descriptor.

**Free texts are exported as written.** An e-mail address or a name typed in a
message, a title or a condition goes with the file. Read it before sharing.

## Import

`POST /workflows/import` takes the file as `template`, and as `workflow` its
content once the importer has completed or changed it. The server checks the
format, the version, the checksum and the services of the file, then the
workflow and the importer's subscriptions, as for a new workflow. The workflow
is written in one transaction and starts disabled. A refused file saves
nothing. A missing subscription is reported as `not_subscribed`, with the
service in `reference`.

The checksum detects a damaged or hand-edited file. It does not prove who wrote
it, since anyone can compute it again: the checks of the workflow are what
protect the importer.

## Older versions

- A server reads every version up to its own, converting an older one before
  checking it. Version 1 is the first, so nothing is converted yet.
- A newer version is refused with `unsupported_version`.
- The version changes when a file of the previous one would be read
  differently, or when a server of the previous one could not read the new
  file. Unknown properties are refused, so adding a field changes the version.
