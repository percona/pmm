> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Standard role permissions

Roles are the sets of permissions and configurations that determine which metrics a user can access in Percona Monitoring and Management (PMM). Each PMM user is associated with a role that includes permissions. PMM Users then inherit permissions defined in the role which then determines the privileges that a user has in PMM.

PMM provides two methods of access control: standard roles (Viewer, Editor, Admin) that determine feature-level permissions, and label-based access control that allows administrators to create custom roles to specify which data can be queried based on specific label criteria, for instance, allowing the QA team to view data related only to test environments.

For more granular data access control, see [Labels for access control](https://docs.percona.com/percona-monitoring-and-management/3/admin/roles/access-control/intro.md) which allows you to restrict which metrics users can query based on labels.

## Role types in PMM

PMM inherits its basic role structure from [Grafana](https://grafana.com/docs/grafana/latest/administration/roles-and-permissions/) but with customizations specific to database monitoring. PMM has three main role types:

- **Admin**: Has access to all resources and features within a PMM instance. This role can manage all aspects of PMM including users, teams, data sources, dashboards, and server settings.
- **Editor**: Can view and edit dashboards, create custom visualizations, work with alerts, and manage specific configurations. Editors cannot modify server-wide settings or manage users.
- **Viewer**: Has read-only access to monitoring data and dashboards. Viewers can query data but cannot make changes to configurations.

## Default role assignment

When a user signs in to PMM for the first time and has no role assigned, they are automatically assigned the default role. Administrators can configure which role is used as the default through the access control settings.

If an Admin has not configured a custom default role, PMM assigns:

- Grafana role: Viewer
- PMM access control: Full Access to all metrics

## Dashboard permissions

Dashboard creators in PMM automatically get Admin permissions for the dashboards they create. Folder permissions cascade to all dashboards within that folder.

## Permission matrix

Use the following matrix to check which permissions users have based on their assigned role:

**Dashboard & Monitoring**

| Permission                                                                  | Viewer | Editor | Admin |
| --------------------------------------------------------------------------- | ------ | ------ | ----- |
| View dashboards                                                             | ✓      | ✓      | ✓     |
| Add, edit, delete dashboards                                                | ✗      | ✓      | ✓     |
| Add, edit, delete folders                                                   | ✗      | ✓      | ✓     |
| View playlists                                                              | ✓      | ✓      | ✓     |
| Add, edit, delete playlists                                                 | ✗      | ✓      | ✓     |
| Access Explore                                                              | ✗      | ✓      | ✓     |
| Query data sources                                                          | ✓      | ✓      | ✓     |
| View Query Analytics (QAN)                                                  | ✓      | ✓      | ✓     |
| Run `EXPLAIN` and view table details in QAN                                 | ✓      | ✓      | ✓     |
| View Percona Toolkit summaries, such as `pt-summary`, on summary dashboards | ✗      | ✓      | ✓     |
| View Insights                                                               | ✓      | ✓      | ✓     |

**Alerting & Advisors**

| Permission                                                                                                            | Viewer | Editor | Admin |
| --------------------------------------------------------------------------------------------------------------------- | ------ | ------ | ----- |
| View alert rules                                                                                                      | ✓      | ✓      | ✓     |
| Add, edit, delete alert rules                                                                                         | ✗      | ✓      | ✓     |
| View fired alerts                                                                                                     | ✓      | ✓      | ✓     |
| Silence alerts                                                                                                        | ✗      | ✓      | ✓     |
| View alert templates                                                                                                  | ✗      | ✓      | ✓     |
| Create alerts from templates                                                                                          | ✗      | ✓      | ✓     |
| Add, edit, delete alert templates                                                                                     | ✗      | ✓      | ✓     |
| View Advisor checks, insights and run history                                                                         | ✗      | ✓      | ✓     |
| Run Advisor checks                                                                                                    | ✗      | ✓      | ✓     |
| Create, edit, clone, test, delete custom Advisor checks                                                               | ✗      | ✗      | ✓     |
| Enable or disable Advisor checks, for all or specific services                                                        | ✗      | ✓      | ✓     |
| View, create, edit, enable, disable, delete and run Advisor schedules                                                 | ✗      | ✓      | ✓     |
| Send a test Advisor email from a schedule                                                                             | ✗      | ✓      | ✓     |
| Turn Advisors on or off, and change history retention, email notifications, default recipients and default severities | ✗      | ✗      | ✓     |

**Configuration & Management**

| Permission                 | Viewer | Editor | Admin |
| -------------------------- | ------ | ------ | ----- |
| View inventory             | ✗      | ✗      | ✓     |
| Add, edit, delete services | ✗      | ✗      | ✓     |
| View server settings       | ✗      | ✗      | ✓     |
| Modify server settings     | ✗      | ✗      | ✓     |
| Add, edit, delete users    | ✗      | ✗      | ✓     |
| Add, edit, delete teams    | ✗      | ✗      | ✓     |
| View backups               | ✗      | ✗      | ✓     |
| Manage backups             | ✗      | ✗      | ✓     |
| View update status         | ✗      | ✗      | ✓     |

**Data sources**

| Permission                     | Viewer | Editor | Admin |
| ------------------------------ | ------ | ------ | ----- |
| View data sources              | ✓      | ✓      | ✓     |
| Add, edit, delete data sources | ✗      | ✗      | ✓     |
| Configure data source access   | ✗      | ✗      | ✓     |

**API access**

| API Path                                                                                                | Minimum role required | Purpose                                                                 |
| ------------------------------------------------------------------------------------------------------- | --------------------- | ----------------------------------------------------------------------- |
| `/v1/alerting`                                                                                          | Viewer                | Access alert information                                                |
| `/v1/advisors`                                                                                          | Editor                | Access advisor functionality                                            |
| `/v1/advisors/checks:`                                                                                  | Editor                | Run, enable and disable Advisor checks                                  |
| `/v1/advisors/checks` (`POST`), `/v1/advisors/checks/{name}` (`PUT`, `DELETE`)                          | Admin                 | Create, edit and delete custom Advisor checks                           |
| `/v1/advisors/checks:test`                                                                              | Admin                 | Test Advisor checks                                                     |
| `/v1/actions`                                                                                           | Viewer                | View, run and cancel actions, such as `EXPLAIN` and `SHOW CREATE TABLE` |
| `/v1/actions:startNodeAction`                                                                           | Editor                | Run `pt-summary` on a node                                              |
| `/v1/actions:startServiceAction` with `pt_mysql_summary`, `pt_mongodb_summary` or `pt_postgres_summary` | Editor                | Run Percona Toolkit database summaries                                  |
| `/v1/backups`                                                                                           | Admin                 | Manage backups                                                          |
| `/v1/inventory/`                                                                                        | Admin                 | Manage inventory items                                                  |
| `/v1/inventory/services:getTypes`                                                                       | Viewer                | View service types                                                      |
| `/v1/management/`                                                                                       | Admin                 | Server management functions                                             |
| `/v1/management/Jobs`                                                                                   | Viewer                | View management jobs                                                    |
| `/v1/server/updates`                                                                                    | Viewer                | Check for updates                                                       |
| `/v1/server/settings/readonly`                                                                          | Viewer                | View read-only settings                                                 |
| `/v1/server/settings`                                                                                   | Admin                 | Configure server settings                                               |
| `/v1/platform:`                                                                                         | Admin                 | Platform management                                                     |
| `/v1/platform/`                                                                                         | Viewer                | Platform information                                                    |
| `/v1/qan`                                                                                               | Viewer                | Query Analytics (QAN)                                                   |
