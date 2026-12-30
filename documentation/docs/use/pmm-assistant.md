# PMM Assistant

PMM Assistant is a chat panel in PMM that answers questions about your databases. It reads PMM with the read-only tools of the [MCP endpoint](../api/mcp.md), and with a few more that read and change what your PMM tab shows, such as the open dashboard and its time range, or that make [pages](#make-a-page-from-an-answer) for you. You don't need an AI client or a token: the tools run in your browser with your PMM session, so your role and [Access Roles](../admin/roles/access-control/intro.md) apply.

The answers come from a model that an administrator connects. Any provider with an OpenAI-compatible API works, such as OpenAI, OpenRouter, or a server of your own, if the model supports tools.

!!! warning "Technical Preview"
    PMM Assistant is in [Technical Preview](../reference/glossary.md#technical-preview) and is subject to change. Use it for testing and evaluation only.

## Data sent to the model provider

PMM Assistant is off until an administrator turns it on. While it is on, PMM Server sends each question, and the PMM data needed to answer it, to the provider that the administrator chose. That data can include:

- query texts with literal values, execution plans and table definitions
- metrics, alerts and Advisor results
- the configuration of database servers
- the names of services, nodes, databases, users and client hosts
- the address and time range of the page that you have open
- the texts of saved investigations that you can read, also those that other users share

Use a provider that you may share this data with, or run the model yourself. For what PMM stores itself, see [Data handling in PMM](../reference/personal_data_handling.md).

## Prerequisites

Before you start, make sure that:

- The [MCP endpoint is on](../api/mcp.md#enable-the-endpoint). The assistant doesn't show without it.
- Users open PMM over HTTPS. The assistant doesn't show over plain HTTP, except on `localhost`.
- You have the Admin role, to connect the model.

## Set up PMM Assistant

To connect a model:
{.power-number}

1. Go to **Configuration > Settings > AI clients**.
2. Under **PMM Assistant**, enter the **Base URL** of the provider's API, the part before `/chat/completions`. For example `https://api.openai.com/v1`, or `http://ollama.example.com:11434/v1` for a server in your network. PMM Server connects to this address, not the browser.
3. Enter the **API key**, unless your server needs none, and the **Model** ID.
4. Turn on **Turn on PMM Assistant for all users** and click **Save**.
5. Click **Test connection** to check that the model answers.

PMM Server keeps the key [encrypted](../admin/security/data_encryption.md) and never returns it. If you change the base URL to another scheme, host or port, PMM Server removes the stored key, so enter the key of the new address.

### Limit the cost

Any signed-in user, Viewers too, can use the model with this key. PMM limits the number of requests, not what they cost, so set a spending limit at the provider.

Each user can have 2 requests to the model in progress and start 60 per minute, on each PMM Server node. A question takes one request for each round of tool calls, 20 at most. Each request can take up to 10 minutes, and can hold up to 2 MiB of text and tool results. The [rate limits](../api/mcp.md#rate-limits) of the MCP tools apply too.

PMM Server logs the user ID, model, duration and result of each request, never its text.

## Ask a question

Click the button in the lower right corner of PMM, and type your question. The assistant also offers ways to start:

- **Needs attention** lists what is wrong now: firing alerts, PMM's alert templates that hold now, failed Advisor checks, and queries that became slower. Click **Ask** next to a problem to have the assistant explain it and suggest a fix, in a new chat. An empty chat shows the first three; [Home](#home) shows the rest. The list has only what your role and Access Roles let you read, and says what it didn't check. To check again, click the button with the time of the last check, next to the title.
- **Ask about this query** and **Ask about this alert** replace the button when a query is selected in Query Analytics, or when the page of an alert rule is open. The smaller button beside it opens the panel without asking.
- **Guided checks** follow a procedure for slow queries, replication lag, connections, locks, memory or disk, with the metrics that PMM collects for MySQL, PostgreSQL and MongoDB.

An answer can include charts, key numbers, and queries from Query Analytics. A chart shows the period that its data covers, and it doesn't update after the answer. To open the same data in PMM, click **Open in Query Analytics** or, for metrics, **Open in Explore**, which needs at least the Editor role.

To check where an answer comes from, open **How this answer was made** at its end: it lists each step in order, with its time range, the reason when a step failed or found nothing, its input and output, and a link to the same data in PMM where there is one.

If you ask for a page, a dashboard or a report, the assistant makes a [page](#make-a-page-from-an-answer) that you can edit, keep and share.

In a long chat, the model gets all earlier questions and answers, but the tool results of only the last two.

## Go back to a chat

PMM Server saves each question with its answer, so you can go on with a chat later, also in another browser. To find a chat, click **History** at the top of the panel. You can search the titles and the questions that you asked, open a chat, and rename it. The page **PMM Assistant** in the main menu lists your five latest chats.

When you close the panel or reload the page, the assistant keeps the chat that you had open. An answer in progress goes on while the panel is closed. It stops when you click **Stop this answer** next to the message box, or start or open another chat, and PMM saves it as far as it got. If you reload the page during an answer, that question and its answer are lost.

If PMM can't save an answer, the panel shows **Not saved** with a **Retry** button. You can go on with the chat, and PMM tries again after the next answer. If you open another chat first, **History** lists the chat under **Not saved**. Your browser tab holds these messages only until you reload the page.

### Who can read your chats

Only you can open your chats in PMM. Administrators can't read them in PMM either.

PMM Server stores chats in its internal database, with the PMM data that the assistant read for each answer. They are [not encrypted](../admin/security/data_encryption.md#what-pmm-encrypts), so people with access to the database, the `/srv` volume or their backups can read them.

### How long PMM keeps your chats

PMM deletes a chat 90 days after its last message. It keeps your 200 latest chats, each with up to 200 messages and 10 MiB.

To delete a chat earlier, open **History**, then click **Delete** in the menu next to the chat. To delete all of them, click **Delete all chats** at the end of the list. You can't undo this.

If an administrator turns the assistant off, PMM keeps your chats, pages, pins and investigations. You can still delete all your chats on the page `https://<pmm-server>/pmm-ui/assistant`.

## Home

While the [MCP endpoint is on](../api/mcp.md#enable-the-endpoint), PMM opens on a Home page that shows, from top to bottom:

- how many critical problems and errors, warnings, and notices PMM found, and how many services report metrics
- a box to ask the assistant a question
- **Needs attention**, with the problems that PMM found
- **Pinned**, with the charts and pages that you keep

The time range at the top applies to everything pinned that shows the latest data. **As saved** goes back to the period of each pin. A pin with a fixed period keeps it, and says so.

The earlier **Home** dashboard is still there: Home has a link to it. If you, your team or your organization [set a home dashboard](dashboards-panels/manage-dashboards/set-custom-dashboard.md), PMM opens on that one instead.

Without a connected model, Home shows the same, with a note instead of the box for questions.

### Pin a chart or a page

To keep a chart, a key number or a list of queries from an answer, click the pin on its card. To keep a page, open it and click **Pin to Home**. You can have up to 30 pins, and move or remove each one.

PMM saves what a pin shows, not its data. It reads the data with your permissions each time you open Home or click **Refresh**. If the card showed data up to the time of the answer, the pin always shows the latest period of the same length. If its period was already over, the pin keeps that period and says so.

Only you can see your pins.

## Make a page from an answer

A page holds an answer as texts, charts, key numbers and lists of queries that you can arrange, keep and share. To make one, do one of the following:

- Ask for it, for example "make a page about the load on this server".
- Ask on Home while **Answer as a page** is on, which it is until you turn it off.
- Under an answer with charts, click **Open as page**.

On the page, you can:

- change the title and the time range
- move a block, make it half as wide, or remove it, and change the texts
- click **Ask for a change** and say what the assistant should add, remove or explain

PMM saves each change at once, and **Undo** takes back the last one. The charts and numbers are read again each time you open the page, with your permissions. The texts aren't: each one shows when it was written, and the numbers in it are from that time. If you can read less now than when a text was written, you still see it, but PMM doesn't send it to the model.

Only you can open your pages. The page **PMM Assistant** in the main menu lists them. You can have 100 pages, each with up to 12 blocks. PMM deletes a page 90 days after its last change, unless you pin it or make a link to it. When you remove its last pin or link, PMM keeps the page for another 90 days.

### Share a page

To show a page to other PMM users, click **Share**, then **Make a link**, and send them the link. It shows the page as it is now: later changes don't show, and its period ends when you made the link.

Anyone who can sign in to this PMM Server can open the link. What they see depends on their own permissions:

- **Data in charts, numbers and tables**: PMM reads it with the permissions of the reader. What they can't read doesn't show.
- **Texts**: they can quote data that you could read, so PMM shows them only to people who could read all of it: the same rule as for a [shared investigation](#who-can-read-an-investigation). For others, the page says that texts are missing.
- **Titles, names and queries of the blocks**: everyone with the link sees them. Before you share a page, check that they hold nothing secret.

A list of problems on a page always shows what is wrong now, also behind a link.

Readers can save a copy of the page as their own. To stop sharing, open **Share** on the page and delete the link. PMM administrators can also delete a link that they open. Copies stay.

If you delete the page, its links stop working.

## Save an investigation

An investigation is a record of a problem: what was seen, why it happened, and how it was fixed. PMM keeps it until somebody deletes it, also when the chat that it comes from is gone.

To save one:
{.power-number}

1. Under the last answer of a chat, click **Save as investigation**. PMM asks the model for a draft of the texts, which counts as one request to the model.
2. Check the draft, which can be wrong, and change it where needed. If there is no draft, fill in the fields yourself.
3. Under **Evidence**, choose the charts and steps of the chat to keep. PMM saves them with the data that the chat showed, and you can't change them later.
4. To let other users read it, turn on **Share with other PMM users**.
5. Click **Save**.

The page **PMM Assistant** lists the latest investigations, and **Show all** opens the full list, where you can search and filter. In an investigation of your own, you can edit the texts, mark it as resolved, go on with its chat, share it or stop sharing it, and delete it.

**Copy as Markdown** copies the texts and the evidence as plain lines, for example for a ticket. The copy has no images, and the addresses of other sites are plain text in it.

Before the assistant looks into why a service has a problem, it searches the investigations that you can read. If the same problem happened before, it says so.

Each user can save 200 investigations, each with up to 200 pieces of evidence and 2 MiB.

### Who can read an investigation

An investigation is private until you share it. Its evidence holds data that your role and Access Roles let you read when you saved it. Other users can read a shared investigation only if both of these apply:

- Their role is at least the one that you had: Viewer, then Editor, then Admin, then Grafana administrator.
- Access Roles don't limit what they can read, which includes everyone while access control is off, or limit it with exactly the same label filters as yours.

For all other users, it isn't in the list, and its address says that there is no such investigation. PMM checks this with the reader's current permissions each time. If nothing limited what you could read when you saved it, users with a limiting Access Role can't read it, even if you turn on access control later.

You can share only an investigation from a saved chat. You also can't share one if its chat holds data that you read with other permissions than you have when you save it, for example because your role changed during the chat. PMM can't tell then who may read that data. If your permissions change later and you edit the texts of a shared investigation, it becomes private for the same reason, and PMM tells you so.

Only you can change your investigations. PMM administrators can delete a shared one that they can read, but not a private one, which they can't see in PMM. Like chats, investigations, pages, links and pins are [not encrypted](../admin/security/data_encryption.md#what-pmm-encrypts) in PMM's internal database.

## Next steps

- [Connect your own AI client to PMM](../api/mcp.md)
- [Limit what users can read with Access Roles](../admin/roles/access-control/intro.md)
- [Read how PMM handles data](../reference/personal_data_handling.md)
