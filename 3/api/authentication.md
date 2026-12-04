> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Service accounts authentication

Service accounts in PMM provide a secure and efficient way to manage access to the PMM Server and its resources. They serve as a replacement for the basic authentication and API keys used in previous versions of PMM (v.2 and earlier).

With service accounts, you can:

- control access to PMM Server components and resources.
- define granular permissions for various actions.
- create and manage multiple access tokens for a single service account.

Creating multiple tokens for the same service account is beneficial in the following scenarios:

- when multiple applications require the same permissions but need to be audited or managed separately. By assigning each application its own token, you can track and control their actions individually.
- when a token becomes compromised and needs to be replaced. Instead of revoking the entire service account, you can rotate or replace the affected token without disrupting other applications using the same service account.
- when you want to implement token lifecycle management. You can set expiration dates for individual tokens, ensuring that they are regularly rotated and reducing the risk of unauthorized access.

## Migrate from API keys

Starting with PMM 3, Grafana service accounts replace API keys for controlling access to PMM Server. Service accounts have limited scopes, so each one gets only the permissions that it needs.

When you upgrade from PMM 2, PMM converts your existing API keys to service accounts with matching service tokens.

To prepare the rest of the upgrade, follow [Migrate PMM 2 to PMM 3](https://docs.percona.com/percona-monitoring-and-management/3/pmm-upgrade/migrating_from_pmm_2.md).

## Service Account name management

To prevent node registration failures, PMM automatically manages service account names that exceed 200 characters using a `{prefix}_{hash}` pattern. For example, a very long service account name will be automatically shortened while maintaining uniqueness:

- **original**: `very_long_mysql_database_server_in_production_environment_with_specific_location_details...`
- **shortened**: `very_long_mysql_database_server_in_prod_4a7b3f9d`

## Generate a service account and token

PMM uses Grafana service account tokens for authentication. These tokens are randomly generated strings that serve as alternatives to API keys or basic authentication passwords.

If [access control](https://docs.percona.com/percona-monitoring-and-management/3/admin/roles/access-control/intro.md) is enabled, though, a token can’t read Query Analytics or metrics data, because it has no access roles to filter the data by.

For these API calls, authenticate with a user account that has the matching access role instead.

Here’s how to generate a service account token:

1. Log in to PMM.
1. From the side menu, click **Users and access > Service accounts**.
1. Click **Add service account**. Specify a unique name for your service account, select a role from the drop-down menu, and click **Create** to display your newly created service account.
1. Click **Add service account token**.
1. In the pop-up dialog, provide a name for the new service token, or leave the field empty to generate an automatic name.
1. Optionally, set an expiration date for the service account token. PMM cannot automatically rotate expired tokens, which means and you will need to manually [update the PMM-agent configuration file](https://docs.percona.com/percona-monitoring-and-management/3/use/commands/pmm-agent.md) with a new service account token. Permanent tokens, on the other hand, remain valid indefinitely unless specifically revoked.
1. Click **Generate token**. A pop-up window will display the new token, which usually has a *glsa\_* prefix.
1. Click **Copy your service token to the clipboard** and store it securely. Now you can use your new service token for authentication in PMM API calls or in your [pmm-agent configuration](https://docs.percona.com/percona-monitoring-and-management/3/use/commands/pmm-agent.md).

## Authenticate

You can authenticate your request using the HTTPS header.

Important

Use the `-k` or `--insecure` parameter to force cURL to ignore invalid and self-signed SSL certificate errors. The option will skip the SSL verification process, and you can bypass any SSL errors while still having SSL-encrypted communication. However, using the `--insecure` parameter is not recommended. Although the data transfer is encrypted, it is not entirely secure. For enhanced security of your PMM installation, you need valid SSL certificates. For information on validating SSL certificates, see [SSL certificates](https://docs.percona.com/percona-monitoring-and-management/3/admin/security/ssl_encryption.md).

```sh
curl -H "Authorization: Bearer <SERVICE_TOKEN>" https://127.0.0.1/v1/version
```

## Use a service token in basic authentication

You can include the service token as a query parameter in a REST API call using the following format. Replace SERVICE_TOKEN with the actual service token you obtained in step 9.

**Example**

```sh
curl -X GET https://service_token:SERVICE_TOKEN@127.0.0.1/v1/version
```

## Use a service token in Bearer authentication (HTTP header)

You can also include the service token in the header of an HTTP request for authentication. To do this, replace `SERVICE_TOKEN` with the actual service token you obtained in step 9.

**Example**

```shell
curl -X GET -H 'Authorization: Bearer <SERVICE_TOKEN>' -H 'Content-Type: application/json' https://127.0.0.1/v1/version
```
