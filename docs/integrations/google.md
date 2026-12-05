# Google Workspace (Docs, Sheets, Slides)

Hecatoncheires can let the AI agent read Google Docs, Sheets and Slides files — a design document someone links in a case thread, a spreadsheet a Job is told to check. The integration is agent-tools only and **read-only**: it sends only `GET` requests under the `drive.readonly` scope, and it does not feed the Source ingestion pipeline.

The agent reads a file **by its URL or file ID**. There is no search tool, so the agent can only open a file that a person, a case field or a prompt has pointed it at.

## 1. Prepare a Service Account

The tools authenticate with [Application Default Credentials](https://cloud.google.com/docs/authentication/application-default-credentials) (ADC), so they run as a Google Cloud service account rather than as a person.

1. Pick the service account the server runs as. On Cloud Run or GKE (Workload Identity) this is the service account already attached to the workload; no key file is needed. Elsewhere, create a service account and point `GOOGLE_APPLICATION_CREDENTIALS` at its key file.
2. In the Google Cloud project that owns the service account, enable the **Google Drive API** and the **Google Sheets API**. Docs and Slides are read through Drive's export endpoint, so the Docs API and the Slides API are not needed.

The service account needs no IAM role for this integration. What it can read is decided entirely by file sharing, as described next.

## 2. Share the Files

A file is readable only when it has been shared with the service account. Share it the way you would share with a colleague: add the service account's email address (`name@project-id.iam.gserviceaccount.com`) as a **Viewer** on the file, on a folder that contains it, or as a member of the shared drive it lives in.

This is the access boundary of the integration. Anyone who can talk to the agent can ask it to read any file the service account can see, so share with the service account only what every user of the agent may read.

A file that is not shared answers `404` from Google. The agent is told that the file does not exist or is not shared, and the failure is logged at `INFO` rather than reported to Sentry — an unshared link pasted into Slack is the normal case, not an operator's defect.

## 3. Configure the Server

The integration is off by default. Turn it on with one flag:

```bash
hecatoncheires serve \
  --google-workspace-enabled \
  ...
```

Or via environment variables:

```bash
export HECATONCHEIRES_GOOGLE_WORKSPACE_ENABLED="true"
```

| Flag | Env Var | Default | Description |
| --- | --- | --- | --- |
| `--google-workspace-enabled` | `HECATONCHEIRES_GOOGLE_WORKSPACE_ENABLED` | `false` | Enable the Google Docs / Sheets / Slides agent tools. |
| `--google-workspace-max-size` | `HECATONCHEIRES_GOOGLE_WORKSPACE_MAX_SIZE` | `262144` | Maximum size in bytes of the text one tool call returns to the agent. |

There is no credential flag: the credentials come from ADC, so no key material passes through a flag or an environment variable owned by Hecatoncheires.

When the tools are enabled you should see `Google Workspace tools enabled` in the logs at startup. When the flag is set but no Application Default Credentials can be found, or the size limit is not positive, the server refuses to start rather than running without the tools.

Pass the same flag to every command that runs agents: `serve`, `tick` (which executes the scheduled Jobs itself) and `assist`.

## 4. Agent Tools

When the integration is enabled, every agent context (interactive mention agent, assist, investigation sub-agents, and Jobs — see [Agent Tools → Tools available by context](../agent_tools.md#tools-available-by-context)) gains the following tools:

| Tool | Purpose |
| --- | --- |
| `google__get_document` | Read a Google Docs document as Markdown, with its title and last modified time. Embedded images are omitted. |
| `google__get_spreadsheet` | List a spreadsheet's sheets (tabs) and read the cell values of one sheet as CSV, as displayed (formulas are evaluated). Reads the tab the URL points at, or the first one; `sheet` selects another tab and `range` (A1 notation) a part of it. |
| `google__get_presentation` | Read the text on the slides of a Google Slides presentation as plain text, in slide order. Images, charts and speaker notes are not included. |

Each tool takes the file's URL (as copied from the address bar or a share link) or its bare file ID.

Investigation sub-agents (proposal case-draft, thread-mode investigation) only receive these tools when the planner explicitly selects the `google` ToolSet for a task — see [Agent Tools](../agent_tools.md) for the ToolSet-selection mechanism.

## Limits

- **Native Google files only.** An uploaded Office file (`.docx`, `.xlsx`, `.pptx`) or a PDF stored in Drive is refused; the agent is told the file type is not supported.
- **Size.** One call returns at most `--google-workspace-max-size` bytes of text. A document or presentation over the limit is cut and returned with `truncated: true`. A sheet is cut on a row boundary, and the agent can read the remaining rows by passing `range`. Google itself refuses to export a document larger than 10 MB.
- **Published-to-the-web links** (`/d/e/...`) are not supported; the agent needs the file's normal edit or share URL.
- **No prompt-injection screening.** Unlike `webfetch`, the content of a file is returned to the agent as-is, the same way Notion pages are. The files are ones your organization chose to share with the service account, but treat a file edited by people outside your organization accordingly.

## See Also

- [Integrations](README.md) — every integration, the credentials each needs, and whether Jobs can use its tools.
- [Agent Tools](../agent_tools.md) — the full agent-tool catalogue and the per-context availability matrix.
