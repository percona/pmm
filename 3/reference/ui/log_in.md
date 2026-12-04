> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Log into PMM

## Basic authentication

Basic authentication is the default method, using usernames and passwords stored in PMM.

To log into PMM with basic authentication:

1. Open a web browser and enter the server name or IP address of the PMM Server host:

*Image: PMM Login*

1. Enter your username and password:
1. **Default credentials:** `admin`/`admin`
1. **AWS deployments:** The default password is your EC2 Instance ID (found in the AWS Console).
1. Click **Log in**.
1. On first login, you’ll be prompted to set a new password. Enter a new password that meets the [password requirements](https://docs.percona.com/percona-monitoring-and-management/3/admin/manage-users/add_users.md#password-requirements) and click **Submit**.

*Image: PMM Home dashboard*

## Other authentication methods

PMM supports all authentication methods available in Grafana, including:

- **LDAP** - Integrate with your directory service
- **OAuth 2.0** - GitHub, GitLab, Google, Azure AD, Okta, and other providers
- **SAML** - Enterprise single sign-on

For setup instructions, see [Grafana’s authentication documentation](https://grafana.com/docs/grafana/latest/setup-grafana/configure-security/configure-authentication/).

## Next steps

- [Create additional users](https://docs.percona.com/percona-monitoring-and-management/3/admin/manage-users/add_users.md)
- [Configure user roles and permissions](https://docs.percona.com/percona-monitoring-and-management/3/admin/roles/index.md)
