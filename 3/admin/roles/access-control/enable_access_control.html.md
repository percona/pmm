> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Enable access control

Access control in PMM lets you restrict user access to specific metrics and Query Analytics data based on their roles. Choose your preferred method to enable this feature:

**Via Docker**

When deploying PMM Server with Docker, enable access control by passing an environment variable:

```sh
docker run -d \
  --name pmm-server \
  -p 443:8443 \
  -e PMM_ENABLE_ACCESS_CONTROL=1 \
  percona/pmm-server:latest
```

**Via Docker Compose**

For Docker Compose deployments, add the environment variable to your `docker-compose.yml` file:

```yaml
services:
  pmm-server:
    image: percona/pmm-server:latest
    ports:
      - "443:8443"
    environment:
      - PMM_ENABLE_ACCESS_CONTROL=1
    volumes:
      - pmm-data:/srv
```

**Via user interface**

To enable access control from the PMM web interface:

1. Log in to PMM with an administrator account.
1. From the main menu, go to **Configuration > Settings > Advanced Settings**.
1. Toggle the **Access Control** toggle.
1. Click **Apply changes** to save your settings.

## After enabling access control

Once access control is enabled:

- All existing users will have full access until you assign specific roles.
- [Create access roles](https://docs.percona.com/percona-monitoring-and-management/3/admin/roles/access-control/create_roles.md) for different user types.
- [Assign the new roles](https://docs.percona.com/percona-monitoring-and-management/3/admin/roles/index.md) to your PMM users.
- Test that restrictions work as expected.
- If your scripts read Query Analytics or metrics data with a service account token, [switch them to a user account](https://docs.percona.com/percona-monitoring-and-management/3/api/authentication.md), because PMM denies service account tokens on these APIs.
