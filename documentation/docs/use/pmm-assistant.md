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
- the names of services, nodes, databases, users, client hosts and the programs that connect
- the address and time range of the page that you have open
- your time zone, and the time of each question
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

### Connect your ticket system

With a ticket address, the button **Create ticket** shows on [pages and investigations](#print-copy-or-create-a-ticket) for all users. It opens the form for a new ticket in your ticket system, with the title and text filled in.

To set the address:
{.power-number}

1. Find the address that opens the form for a new ticket with its fields filled in. Your ticket system's documentation describes it.
2. Under **PMM Assistant**, enter it as the **Ticket address**, with these placeholders where the values go:

    - `{title}`: the title. The address must have it.
    - `{text}`: the content as Markdown.
    - `{link}`: the address of the page or investigation in PMM.

3. Click **Save**.

For example, for Jira Data Center, with the IDs of your project and issue type:

```
https://jira.example.com/secure/CreateIssueDetails!init.jspa?pid=10000&issuetype=1&summary={title}&description={text}
```

For ServiceNow, with the name of your instance:

```
https://example.service-now.com/nav_to.do?uri=incident.do?sys_id=-1%26sysparm_query=short_description={title}^description={text}
```

This address opens the form for a new incident. A `^` separates the fields, so you can add others, such as `^urgency=2`. Keep the `%26` as it is: it stands for an `&` that belongs to the address of the form. In the title and text, PMM replaces each `^` with a space.

The address must start with `http://` or `https://`, can't hold a username or password, and can have up to 2048 characters. PMM Server doesn't connect to it: the form opens in the user's browser, and users create the ticket with their own account in the ticket system.

### Limit the cost

Any signed-in user, Viewers too, can use the model with this key. You can limit how many tokens each user can take per day. A token is a piece of text, a few characters long, that providers count and charge for. PMM has no limit in money, so also set a spending limit at the provider.

To limit the tokens:
{.power-number}

1. Under **PMM Assistant**, enter the **Tokens per user and day**: input and output together, as a whole number, such as `500000`. Leave it empty for no limit.
2. Choose what happens at the limit:

    - To stop there, turn on **Refuse questions over the limit**. The panel says when users can ask again. An answer that reaches the limit halfway stops.
    - To only tell users that they are over the limit, leave it off. They can go on.

3. Click **Save**.

A day starts at 00:00 UTC. PMM adds the tokens of a request when it ends, so users can go somewhat over the limit. All service accounts count as one user.

#### Requests

Each user can have 2 requests to the model in progress and start 60 per minute, on each PMM Server node. A question takes one request for each round of tool calls, 20 at most. Each request can take up to 10 minutes, and can hold up to 2 MiB of text and tool results. The [rate limits](../api/mcp.md#rate-limits) of the MCP tools apply too.

PMM Server logs the user ID, model, duration and result of each request, never its text.

### See the tokens and cost of all users

To see who uses how much, go to **Configuration > Settings > AI clients** and, under **PMM Assistant**, click **See the tokens and cost by day, user and model**. The page needs the Admin role. It shows the last 7, 30 or 90 days, in UTC, with:

- the tokens, requests and cost in total
- the tokens per day
- the tokens, requests and cost of each user, and of each model

These numbers include the drafts of [investigations](#save-an-investigation). All service accounts are together in one line. PMM keeps the numbers for 90 days.

Tokens and cost are what the provider reports. If it reports no tokens for a request, for example because the user stopped the answer, PMM estimates them from the length of the question and the answer. PMM doesn't know the prices of models and never estimates a cost: many providers send none, and then the cost is **Unknown**. If only some requests came with a cost, the page says for how many it is missing.

## Ask a question

Click the button in the lower right corner of PMM, and type your question. The assistant also offers ways to start:

- **Needs attention** lists what is wrong now: firing alerts, PMM's alert templates that hold now, failed Advisor checks, and queries that became slower. Click **Ask** next to a problem to have the assistant explain it and suggest a fix, in a new chat. For an alert, the button is [**Investigate**](#investigate-an-alert). An empty chat shows the first three; [Home](#home) shows the rest. The list has only what your role and Access Roles let you read, and says what it didn't check. To check again, click the button with the time of the last check, next to the title.
- **Ask about this query** and **Investigate this alert** replace the button when a query is selected in Query Analytics, or when the page of an alert rule is open. The smaller button beside it opens the panel without asking.
- **Guided checks** follow a procedure for slow queries, replication lag, connections, locks, memory or disk, with the metrics that PMM collects for MySQL, PostgreSQL and MongoDB.

An answer can include charts, key numbers, and queries from Query Analytics. A chart shows the period that its data covers, and it doesn't update after the answer. To open the same data in PMM, click **Open in Query Analytics** or, for metrics, **Open in Explore**, which needs at least the Editor role.

The times in answers and charts are in the time zone of your PMM profile, or in that of your browser if you didn't set one. When you name a time in a question, use the same time zone.

The table under a chart shows the lowest, average, highest and last value of each line. If the level of a line changed for good in that period, PMM shows when, and the typical value before and after. PMM calculates these numbers from the points of the chart, not the model. It leaves out short peaks, regular ups and downs, and changes under 20%, so a chart without such a line can still show something worth a look.

To check where an answer comes from, open **How this answer was made** at its end: it lists each step in order, with its time range, the reason when a step failed or found nothing, its input and output, and a link to the same data in PMM where there is one.

Below that, you see how many tokens the answer took and, if the provider sent it, its cost, for example **37.5k tokens · $0.0028**. Click it to see the input, how much of it came from the provider's cache, and the output. If your provider doesn't report tokens, nothing shows.

If you ask for a page, a dashboard or a report, the assistant makes a [page](#make-a-page-from-an-answer) that you can edit, keep and share.

In a long chat, the model gets all earlier questions and answers, but the tool results of only the last two.

## Investigate an alert

When an alert fires, the assistant can look into it: what fires and since when, the likely cause with data from before and after the start, and the fix. To start, do one of the following:

- In a notification, open the link **investigate_url**, then click **Investigate**.
- On the page **PMM Assistant**, choose one or more alerts under [**From an alert**](#investigate-several-alerts-together), then click **Investigate**.
- In **Needs attention**, click **Investigate** next to the alert.
- In **Alerts > Status**, choose **Investigate** in the menu of the alert's row, or open the alert's details and click **Investigate** there.
- On the page of an alert rule, click **Investigate this alert**.

The assistant works in your browser, with your permissions, and answers in a new chat. You can [save the result](#save-an-investigation).

### Investigate several alerts together

When several alerts fire at once, they can have one cause. The page **PMM Assistant** lists the alerts that fire now under **From an alert**: the most severe first, then the newest. Pending and silenced alerts aren't in the list. PMM updates it every 30 seconds.

Choose up to 10 alerts and click **Investigate**. The assistant gets all of them in one question, and looks for a common cause and for the alert that came first.

If you can read a [saved investigation](#save-an-investigation) about the same alert rule, the alert has a link to it: **Seen before**, or **Seen on another service** when the investigation is about other services. If there are several, the link opens the one that changed last.

### Open an alert from a notification

The link in a notification opens a PMM page about that alert. If you aren't signed in, PMM asks you to sign in first and then opens the page. It shows the alert's state and since when, its severity, service, node and description, a link to its rule, and the saved investigations of the service that you can read. If you can't see the rule, the page says that the alert isn't found.

Opening the link sends nothing to the model. The assistant starts only when you click **Investigate**, and the question holds what PMM reads about the alert, not what the link says.

The page also covers these cases:

- **Several alerts match the link**: the page lists them, and you choose one.
- **The alert doesn't fire anymore**: the page shows when it last fired, if Grafana still knows, and you can ask what happened.
- **The assistant is off**: the page still shows the alert, without the button.

### Add the link to alert rules

PMM adds the link, as the annotation `investigate_url`, to its [built-in alert rules](../alert/built_in_alerts.md) and to each rule that you create from an alert template. If a template has its own `investigate_url` annotation, PMM keeps that one.

Rules that you created with an earlier version of PMM, and rules that you didn't create from a template, don't have the link. To add it to a rule:
{.power-number}

1. Go to **Alerts > Alert rules** and edit the rule.
2. Under **Configure notification message**, click **Add custom annotation**.
3. Enter `investigate_url` as the name and the following text as the value, on one line:

    ```
    {% raw %}{{ reReplaceAll "/graph/?$" "" externalURL }}/pmm-ui/alerting/investigate?rule={{ urlquery $labels.__alert_rule_uid__ }}{{ with $labels.service_name }}&service={{ urlquery . }}{{ end }}{{ with $labels.node_name }}&node={{ urlquery . }}{{ end }}{% endraw %}
    ```

4. Save the rule.

Grafana fills in PMM's address, the rule, and the service and node of the alert. If the query of the rule returns no `service_name` or `node_name` label, the link opens all alerts of the rule that fire. The address is PMM's [public address](../configure-pmm/advanced_settings.md#public-address), so set it to one that the readers of your notifications can open.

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

### Print, copy or create a ticket

On a page, open the menu **More actions**. On a shared page and in an investigation, the same actions are buttons:

- **Print or save as PDF** opens the print dialog of your browser, where you can also choose to save a PDF. The print has only the content, in light colors, with lists and query texts in full. Its header shows the title, who printed it and when, and for a page its time range.
- **Copy as Markdown** copies the texts and the data that you see as plain lines. The copy has no images, and the addresses of other sites are plain text in it.
- **Create ticket** opens the form for a new ticket in a new tab, if an administrator [set a ticket address](#connect-your-ticket-system). Check the text there before you save the ticket. If it is too long for an address, PMM leaves out the end and adds the link to the rest. PMM doesn't learn the number of the new ticket, so [save it on the investigation](#save-the-ticket-of-an-investigation) yourself.

A print, a copy and a ticket hold data that your permissions let you read. PMM can't limit who reads them after that.

The link in a ticket doesn't give anyone access:

- **Your own page**: only you can open it. To give others a link, [share the page](#share-a-page) and create the ticket from the shared page.
- **A shared page**: anyone who can sign in to this PMM Server can open it, and sees what their permissions let them read.
- **An investigation**: only you can open it until you share it. Then the users who [can read it](#who-can-read-an-investigation) can.

#### Save the ticket of an investigation

An investigation of your own can keep the ticket that it belongs to:
{.power-number}

1. Click **Link ticket** on the investigation. If it has no ticket yet, the same dialog opens after you click **Create ticket**.
2. Under **Ticket**, enter the number or name from your ticket system, such as `INC0010023`.
3. Under **Address**, you can paste the address of the ticket, so that PMM links to it.
4. Click **Save**.

Everyone who can read the investigation sees the ticket. It is also in the list of investigations, where you can search for it, and in prints and copies. When the assistant finds the investigation, the model gets the ticket's number but not its address. To change or remove the ticket, click **Edit ticket**.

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

An investigation is a record of a problem: what was seen, when it happened, why, and how it was fixed. PMM keeps it until somebody deletes it, also when the chat that it comes from is gone.

To save one:
{.power-number}

1. Under the last answer of a chat, click **Save as investigation**. PMM asks the model for a draft of the texts, which counts as one request to the model.
2. Check the draft, which can be wrong, and change it where needed. If there is no draft, fill in the fields yourself.
3. Under **Timeline**, check what happened and when. To change the list, edit an event, remove it, or click **Add an event**. The times are in the time zone of your PMM profile, and a timeline can have 30 events.
4. In **Confidence in the root cause**, choose how sure the root cause is, or **Not set**, and say why.
5. Under **Evidence**, choose the charts and steps of the chat to keep. PMM saves them with the data that the chat showed. Charts of a page that the chat made are loaded again, for the time of the answer.
6. To let other users read it, turn on **Share with other PMM users**.
7. Click **Save**.

If you started the chat with **Investigate** or **Investigate this alert**, PMM also saves which alert rules it is about. When one of them fires again, the page **PMM Assistant** shows that [the alert was seen before](#investigate-several-alerts-together).

The page **PMM Assistant** lists the latest investigations, and **Show all** opens the full list, where you can search and filter. In an investigation of your own, you can edit the texts, the timeline and the confidence, mark it as resolved, go on with its chat, share it or stop sharing it, and delete it.

You can also [print an investigation, copy it as Markdown, or create a ticket from it](#print-copy-or-create-a-ticket), with its evidence.

An investigation also shows up to three **Similar investigations** that you can read, so that you can see whether the problem happened before. PMM finds them without the model. When there are none, the section isn't there.

Before the assistant looks into why a service has a problem, it searches the investigations that you can read. If the same problem happened before, it says so.

Each user can save 200 investigations, each with up to 199 pieces of evidence and 2 MiB.

### Update an investigation from its chat

When you ask more in a chat after you saved it, you can take the newer answers into the investigation:
{.power-number}

1. Open the chat. If you are on the page of the investigation, click **Continue in chat**.
2. Ask your question.
3. Under the last answer, click **Update investigation**. If you saved more than one investigation from the chat, choose which one to update. To keep the saved one as it is, click **Save as a new one** instead.
4. Check what the model proposes, which counts as one request to the model. Where a field differs from the investigation, you see what is saved now. To go back to it, click **Keep what is saved**.
5. Under **Evidence**, choose what to keep. The saved evidence and the newer charts are selected, and what you left out before is not. Your choice replaces the saved evidence.
6. Click **Save**.

Nothing changes until you save. The services of the investigation stay the same.

You can't update an investigation from its chat when the chat is gone, but you can still edit its texts.

### Who can read an investigation

An investigation is private until you share it. Its evidence holds data that your role and Access Roles let you read when you saved it. Other users can read a shared investigation only if both of these apply:

- Their role is at least the one that you had: Viewer, then Editor, then Admin, then Grafana administrator.
- Access Roles don't limit what they can read, which includes everyone while access control is off, or limit it with exactly the same label filters as yours.

For all other users, it isn't in the list, and its address says that there is no such investigation. PMM checks this with the reader's current permissions each time. If nothing limited what you could read when you saved it, users with a limiting Access Role can't read it, even if you turn on access control later.

You can share only an investigation from a saved chat. You also can't share one if its chat holds data that you read with other permissions than you have when you save it, for example because your role changed during the chat. PMM can't tell then who may read that data. If your permissions change later and you edit the texts of a shared investigation, or update it from its chat, it becomes private for the same reason, and PMM tells you so. You can't share it again after that.

Only you can change your investigations. PMM administrators can delete a shared one that they can read, but not a private one, which they can't see in PMM. Like chats, investigations, pages, links and pins are [not encrypted](../admin/security/data_encryption.md#what-pmm-encrypts) in PMM's internal database.

## Next steps

- [Connect your own AI client to PMM](../api/mcp.md)
- [Limit what users can read with Access Roles](../admin/roles/access-control/intro.md)
- [Read how PMM handles data](../reference/personal_data_handling.md)
