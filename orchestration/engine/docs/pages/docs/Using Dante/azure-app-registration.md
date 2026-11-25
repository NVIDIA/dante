 # Azure App Registration for Dante

 ## Overview

 Dante uses an Azure application (Service Principal) to create and manage resources such as AKS clusters and supporting infrastructure. This guide explains how to register the application, set required permissions, and capture credentials for use in Dante.

 ## Register the Application

 Create an application registration in Microsoft Entra ID using your
 organization's standard identity and security approval process. Record the
 Application (client) ID and Directory (tenant) ID, then create or select the
 corresponding service principal under Enterprise Applications.

 ## Post-Registration Steps in Azure Portal

 ### Set Owners and Properties (Enterprise Application)

 - Navigate to: Microsoft Entra ID > Enterprise Applications > your application.

 - Update:

   - Owners and Users and Groups: add appropriate owners.

   - Properties: ensure "Enabled for users to sign in" and "Visible to users" are set to "Yes".

 ### Manage the App Registration

 From the Enterprise Application page, follow the banner link: "If this application resides in your tenant, you can manage additional properties on the application registration." to the App Registration.

 In the App Registration (Manage panel):

 - Add additional owners.

 - Create a Client Secret (Certificates & secrets): this, along with the Application (client) ID, Directory (tenant) ID, and the Service Principal (Enterprise Application) object ID, will be used to authenticate.

 ## Assign Azure Roles at Subscription Scope

 Dante creates resource groups and cluster resources. Grant the service
 principal the least-privileged roles required by the workflows you intend to
 run, following your organization's access-control policy.

 - Go to: Subscriptions > your subscription > Access control (IAM).

 - Add Role Assignment:

   - Role: a role approved for the required resource operations

   - Assign access to: User, Group, or Service Principal

   - Member: select your application (search by Application or Service Principal ID)

 ## Configure Dante (AKS Client)

 Add the Azure credentials to the `aks` client section of your `dante.yaml`:

 ```yaml
 aks:
   tenant_id: "<DIRECTORY_TENANT_ID>"             # Azure Tenant ID
   subscription_id: "<SUBSCRIPTION_ID>"           # Azure Subscription ID
   location: "eastus"                             # Region for resources
   resource_group_name: "rg-dante"                # Resource group to use/create
   client_id: "<APPLICATION_CLIENT_ID>"           # App registration (client) ID
   client_secret: "<CLIENT_SECRET_VALUE>"         # Client secret value
 ```

 Alternatively, set these as environment variables before running Dante:

 - `AZURE_TENANT_ID`

 - `AZURE_SUBSCRIPTION_ID`

 - `AZURE_LOCATION`

 - `AZURE_RESOURCE_GROUP`

 - `AZURE_CLIENT_ID`

 - `AZURE_CLIENT_SECRET`

 ## Running Dante

 - Deploy a workspace:

   ```bash
   just dante-deploy ./workspaces/my-workspace
   ```

 - Destroy a workspace:

   ```bash
   just dante-destroy ./workspaces/my-workspace
   ```
