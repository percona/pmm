# Configure PMM Server on AWS

Complete the essential security configuration, user management, and ongoing maintenance for your PMM Server deployment on AWS.

## Prerequisites

Before configuring your PMM Server, ensure you have:

- completed [planning your PMM Server deployment](../aws/plan_aws.md) including instance sizing, storage, and network requirements
- successfully [deployed PMM Server from AWS Marketplace](../aws/deploy_aws.md) 
- completed the [initial login and changed default credentials](../aws/deploy_aws.md#initial-pmm-server-access)
- your PMM Server instance running and accessible via HTTPS

## Secure your deployment

### Configure SSL/TLS

Replace the self-signed certificate with a proper SSL certificate for production.

=== "Let's Encrypt certificate"
    If you want to use a free Let's Encrypt certificate:
    {.power-number}

    1. Make sure that the domain name is pointing to your PMM Server's IP address.
    2. Allow inbound TCP port `80` in the security group of the instance. Let's Encrypt connects to this port to validate the domain.
    3. Install and configure:
    ```bash
    # Install certbot
    sudo dnf install certbot

    # Obtain certificate (replace yourdomain.com)
    sudo certbot certonly --standalone -d pmm.yourdomain.com

    # Stop PMM temporarily
    systemctl --user stop pmm-server

    # Configure PMM to use the certificate
    sudo cp /etc/letsencrypt/live/pmm.yourdomain.com/fullchain.pem /home/admin/volume/srv/nginx/certificate.crt
    sudo cp /etc/letsencrypt/live/pmm.yourdomain.com/privkey.pem /home/admin/volume/srv/nginx/certificate.key
    sudo chown admin:admin /home/admin/volume/srv/nginx/certificate.*
    sudo chmod 600 /home/admin/volume/srv/nginx/certificate.*

    # Restart PMM Server
    systemctl --user start pmm-server
    ```

=== "Commercial certificate"
    If you have a commercial SSL certificate:
    {.power-number}

    1. Upload certificate files:
       ```bash
       scp -i /path/to/your-key.pem certificate.crt admin@<instance-ip>:/tmp/
       scp -i /path/to/your-key.pem private.key admin@<instance-ip>:/tmp/
       ```

    2. Install certificates:
       ```bash
       sudo mv /tmp/certificate.crt /home/admin/volume/srv/nginx/
       sudo mv /tmp/private.key /home/admin/volume/srv/nginx/certificate.key
       sudo chown admin:admin /home/admin/volume/srv/nginx/certificate.*
       sudo chmod 600 /home/admin/volume/srv/nginx/certificate.*
       systemctl --user restart pmm-server
       ```

### Harden network access

The PMM Server instance runs `firewalld` as an operating system-level firewall, in addition to AWS Security Groups. By default, `firewalld` allows inbound traffic on ports `22` (SSH), `80` (HTTP) and `443` (HTTPS). PMM Server listens only on port `443`.

Port `80` is needed only to validate and renew a Let's Encrypt certificate. If you don't use Let's Encrypt, close port `80`:

```sh
# SSH to PMM Server
ssh -i /path/to/your-key.pem admin@<your-instance-ip>

# Review the current firewall rules
sudo firewall-cmd --list-all

# Close port 80
sudo firewall-cmd --permanent --remove-port=80/tcp
sudo firewall-cmd --reload
```
## Manage users and access

After the initial setup, create additional user accounts in PMM for your team members. Follow the principle of least privilege when assigning user roles.
{.power-number}

1. Go to **Users and access > Users**.
2. Click **New user** and configure the user with an appropriate role:

    - **Admin**: Full system access
    - **Editor**: Dashboard editing, no system config
    - **Viewer**: Read-only access

3. Limit access based on job responsibilities and use viewer accounts for stakeholders who only need to see metrics.

## Configure network and IP

By default, your EC2 instance will have a private IP for internal VPC network access. You can configure your PMM Server to use only a private IP or a static Elastic IP.

=== "Use private IP only"
    **During EC2 instance creation:**
    {.power-number}

    1. In the **Network Settings** section, uncheck **Auto-assign public IP**.
    2. Do not assign an Elastic IP to the instance.
    3. To access PMM Server using only a private IP, ensure you're connected to your VPC and use the private IP address for access.

    **For an existing instance:**
    {.power-number}

    1. If a public IP is assigned, remove it by disassociating it in the EC2 console.
    2. If an Elastic IP is assigned, disassociate it from the instance.
    3. To access PMM Server using only a private IP, ensure you're connected to your VPC and use the private IP address for access.

=== "Use Elastic IP"
    For a static, public-facing IP address:
    {.power-number}

    1. Allocate an Elastic IP address in the EC2 console:

        ![Allocate Elastic IP address](../../../../images/aws-marketplace.pmm.ec2.ip.allocate.png)
    2. Associate the Elastic IP address with your EC2 instance's network interface ID:
        ![Associate Elastic IP](../../../../images/aws-marketplace.pmm.ec2.ip.associate.png)

    !!! note
        Associating a new Elastic IP to an instance with an existing Elastic IP will disassociate the old one, but it will remain allocated to your account.

For detailed information on EC2 instance IP addressing, see the [AWS documentation on using instance addressing](https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/using-instance-addressing.html).

## Expand storage capacity

### Resize PMM data volume

When monitoring more hosts or extending data retention, you may need additional storage space. The PMM Server instance checks the size of the data volume every five minutes and extends the filesystem automatically, so you only resize the EBS volume.

To resize the data volume:
{.power-number}

1. Increase the EBS volume size in the AWS Console following the [AWS documentation](https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/ebs-modify-volume.html).

2. Wait up to five minutes, then verify that the filesystem has grown:

    ```sh
    # SSH to your PMM instance
    ssh -i /path/to/your-key.pem admin@<pmm-server-ip>

    # Verify the expansion
    df -h /home/admin/volume
    ```

    The filesystem uses 80% of the volume size. For example, a 200 GB volume gives a 160 GB filesystem.

3. If the filesystem has not grown, run the resize script manually:

    ```sh
    sudo /var/lib/cloud/scripts/per-boot/resize-xfs
    ```

### Resize root volume

If the root filesystem runs low on space:
{.power-number}

1. Increase the root EBS volume in the AWS Console.
2. Expand the disk from AWS Console/CLI to the desired capacity:

    - Log in to the PMM EC2 instance and verify that the disk capacity has increased. For example, if you have expanded disk from 8G to 10G, `dmesg`:

        ```sh
        # dmesg | grep "capacity change"
        [63175.044762] nvme0n1: detected capacity change from 8589934592 to 10737418240
        ```

    -  Use the `lsblk` command to see that our disk size has been identified by the kernel correctly, but LVM2 is not yet aware of the new size:

        ```sh
        # lsblk
        NAME                      MAJ:MIN RM   SIZE RO TYPE MOUNTPOINT
        nvme0n1                   259:1    0    10G  0 disk
        └─nvme0n1p1               259:2    0     8G  0 part /
        ...
        ```

    -  For volumes that have a partition, such as the root volume shown in the previous step, use the `growpart` command to extend the partition:

        ```sh
        # growpart /dev/nvme0n1 1
        CHANGED: partition=1 start=2048 old: size=16775168 end=16777216 new: size=20969439 end=20971487
        ```

    - Verify that the partition reflects the increased volume size, use the `lsblk` command again:

        ```txt
        # lsblk
        NAME                      MAJ:MIN RM   SIZE RO TYPE MOUNTPOINT
        nvme0n1                   259:1    0    10G  0 disk
        └─nvme0n1p1               259:2    0    10G  0 part /
        ...
        ```

    -  Extend the XFS file system on the root volume by `xfs_growfs` command:

        ```sh
        # xfs_growfs -d /
        meta-data=/dev/nvme0n1p1         isize=512    agcount=4, agsize=524224 blks
                =                       sectsz=512   attr=2, projid32bit=1
                =                       crc=1        finobt=0 spinodes=0
        data     =                       bsize=4096   blocks=2096896, imaxpct=25
                =                       sunit=0      swidth=0 blks
        naming   =version 2              bsize=4096   ascii-ci=0 ftype=1
        log      =internal               bsize=4096   blocks=2560, version=2
                =                       sectsz=512   sunit=0 blks, lazy-count=1
        realtime =none                   extsz=4096   blocks=0, rtextents=0
        data blocks changed from 2096896 to 2621120
        ```

    -  Verify that file system reflects the increased volume size:

        ```sh
        # df -hT /
        Filesystem     Type  Size  Used Avail Use% Mounted on
        /dev/nvme0n1p1 xfs    10G  5,6G  4,5G  56% /
        ```

### Upgrade EC2 instance class
Scale your PMM Server by upgrading to a larger instance when CPU or memory usage becomes a bottleneck. 

PMM fully supports resizing EC2 instances, as long as you follow the steps outlined in the [AWS EC2 resizing guide](https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/ec2-instance-resize.html).


!!! note "Data safety"
    PMM uses a separate EBS volume for monitoring data, so changing instance types doesn't affect your collected metrics or dashboards.

To upgrade the instance type:
{.power-number}

1. Open the Amazon EC2 console.

2. In the navigation pane, choose **Instances**.

3. Select the instance and choose **Actions > Instance state > Stop instance**.

4. In the **Change instance type** dialog box, select the instance type that you want.

    ![Change instance](../../../../images/aws-marketplace.pmm.ec2.instance.upgrade.png)

5. Choose **Apply** to accept the new settings and start the stopped instance.

## Configure PMM Clients 

### Set server URL 

Configure the PMM Server URL for client connections:

=== "Public deployment"
    ```bash
    PMM_SERVER_URL="https://<elastic-ip-or-domain>:443"
    ```

=== "Private deployment"
    ```bash
    PMM_SERVER_URL="https://<private-ip>:443"
    ```

### Configure authentication

PMM Client authentication uses the same credentials you set for the web interface:

```bash
# Example PMM Client configuration command
pmm-admin config --server-insecure-tls --server-url=https://admin:your-password@<pmm-server-ip>:443
```

### Test connection

Test PMM Client connectivity:

```bash
# Test PMM Server connectivity
curl -k https://<pmm-server-ip>:443/v1/server/readyz
# Expected response: {}

# Test API authentication
curl -k -u admin:your-password https://<pmm-server-ip>:443/v1/server/version
# Expected response: JSON that includes the PMM Server version
```

## Back up and restore 

To restore PMM Server from a backup:
{.power-number}

1. Create a new volume using the latest snapshot of the PMM data volume:

    ![Create Volume](../../../../images/aws-marketplace.pmm.ec2.backup2.png)

2. Stop the PMM Server instance.

3. Detach the current PMM data volume:

    ![Detach Volume](../../../../images/aws-marketplace.pmm.ec2.backup3.png)

4. Attach the new volume:

    ![Attach Volume](../../../../images/aws-marketplace.pmm.ec2.backup4.png)

5. Start the PMM Server instance. 
The restore process typically takes 5-15 minutes depending on volume size and AWS region performance.

## Remove PMM Server from AWS

!!! danger "Data loss warning"
    Removing PMM Server permanently deletes its data. Ensure that you have completed all backup procedures before you terminate the instance and delete its data volume.

!!! note "Data volume"
    By default, AWS keeps the PMM data volume when you terminate the instance, and continues to bill for it. To stop the storage charges, delete the volume after you terminate the instance.

To permanently delete your PMM Server instance and clean up resources:

=== "From the AWS console (UI)"
    Use the AWS console for a visual, step-by-step termination process:
    {.power-number}

    1. Go to the **EC2 Console**.

    2. Find the instance you want to remove.
       ![EC2 Console](../../../../images/aws-marketplace.pmm.ec2.remove1.png)

    3. Open the **Instance state** menu and select **Terminate instance**.
       ![Terminate Instance](../../../../images/aws-marketplace.pmm.ec2.remove2.png)

    4. Confirm termination.

=== "From AWS CLI"
    Use the AWS CLI when you want to automate termination with cleanup:
    {.power-number}

    1. Create a final backup:
       ```bash
       aws ec2 create-snapshot --volume-id $DATA_VOLUME_ID --description "Final backup before termination"
       ```

    2. Disconnect all PMM clients:
       ```bash
       # On each monitored server
       pmm-admin remove --all
       ```

    3. Export configuration:
       ```bash
       podman  exec pmm-server pmm-admin summary > pmm-final-config.txt
       ```

    4. Stop PMM services:
       ```bash
       podman stop pmm-server
       ```

    5. Terminate the instance:
       ```bash
       aws ec2 terminate-instances --instance-ids i-1234567890abcdef0
       ```

    6. Clean up AWS resources (optional):
       ```bash
       # Release Elastic IP if allocated
       aws ec2 release-address --allocation-id eipalloc-12345678

       # Delete the PMM data volume after the instance is terminated
       aws ec2 wait instance-terminated --instance-ids i-1234567890abcdef0
       aws ec2 delete-volume --volume-id $DATA_VOLUME_ID
       ```

## Next steps

With your PMM Server fully configured and secured:

- [Configure PMM clients](../../../install-pmm-client/index.md) to start monitoring your infrastructure
- [Configure SSL certificates](../../../../admin/security/ssl_encryption.md) for production use
- [Set up monitoring alerts](../../../../alert/index.md) for proactive monitoring


