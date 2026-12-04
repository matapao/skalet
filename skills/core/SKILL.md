---
name: skalet-core
description: Use when an app requests managed sessions, calls workspace connectors or needs owner approval for external transfers.
---

# Managed tools and approvals

Skalet maintains the connector catalog. The owner registers a fixed HTTPS or loopback endpoint, reviews its tools and enables the connection. Catalog revisions bind an approved operation to the connection and its current tool definitions. Sign-in credentials stay in Skalet's gateway.

Whatever is behind a connector, agents and pages see MCP tools. An MCP server gives its own. One that asks for a sign-in gets it from the owner in Settings, in the browser, as MCP's authorization describes: Skalet registers itself with the provider, or uses a client the owner made there, and holds the tokens. A REST API joins by its description (`schemas/connector-api.schema.json`), which the owner pastes or uploads in Settings. The description gives its base address and its operations, each one tool: its parameters become the tool's input, a GET that writes nothing only reads and a DELETE destroys. A parameter can go to the API by another name, inside a body object, or as base64, and headers made from the inputs can go on every call. It also lists the inputs the owner fills in once and says how calls sign in: a key made from those inputs, or an OAuth 2 grant (client credentials, a refresh token, a login, or the owner's sign-in in the browser). Skalet's gateway alone holds the inputs and tokens. It removes the fields the description omits from every answer and keeps to the API's calls a minute. A changed description is another catalog.

An MCP server's resources and prompts come as it offers them, in MCP 2026-07-28 or an older version, whichever it speaks. A page lists a connection's resources and prompts by the id `resolve` gives (`connectors.resources`, `connectors.prompts`), reads one (`connectors.read`) and gets one with its arguments (`connectors.prompt`). The server may ask a question in the middle of a call, a read or a prompt. Give the request an `answer` function and the question comes to it, a form whose answer the request carries back; without one, Skalet declines it. `skalet mcp` lists them too: resources at `skalet://connections/<id>/` followed by the server's own address, prompts as `gw___<id>__<prompt>`.

An app's page runs its agents' work through the session gateway (`runtime.md`). Each turn receives only the tools it names of those the owner enabled, and the functions the page offers it and answers itself. A Door-enabled app can require owner approval for transfers.
