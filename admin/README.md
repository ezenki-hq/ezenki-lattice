# Lattice Admin

The Admin module is an independent Go module for trusted application modules that manage administrators, authentication pipelines, permissions, and role assignments. It has no HTTP or frontend dependencies.

## Installation and initialization

The application owns database connections. Admin requires Data and optionally discovers Event. Admin Setup registers its schemas and prepares local providers; Initialize performs migrations, permission synchronization, protected-role provisioning, and optional initial administrator creation. Run-only services skip these persistent writes. Use an initialization-only service with all schema and permission contributors for shared application state.

Admin registers its six internal models with `data.ModelRegistration{DashboardExcluded: true}` so they remain available to Admin and GORM while staying out of the optional Data Dashboard. If an application pre-registers an Admin model key, use the same exclusion descriptor. Admin Setup rejects a matching pre-registration that omitted the exclusion rather than exposing administrator credentials or internal authorization records.

```go
adminModule, err := admin.New(admin.Config{
    JWTSigningSecret: secretFromApplication,
    JWTIssuer: "example-app",
    AccessTokenLifetime: 15 * time.Minute,
    AuthenticationAttemptExpiration: 5 * time.Minute,
    AuthenticationPipeline: []string{"approval"},
})
if err != nil { return err }
modules := map[string]core.Module{"data": dataModule, "admin": adminModule, "approval": approvalModule}
return core.RunLattice(ctx, modules) // StandardStrategy; use InitializeOnlyStrategy for a one-shot job
```

For checkout development, add the repository's Core, Data, and Event modules to the application's workspace or local replacements. The application chooses the GORM database driver.

## Configuration and bootstrap

Construct `admin.Config` in application code. Admin does not read environment variables or configuration files. `JWTSigningSecret` must contain at least 32 bytes. Set a non-empty `JWTIssuer`, positive `AccessTokenLifetime`, and positive `AuthenticationAttemptExpiration`. Keep signing material in the application's secret manager and never log it.

`AuthenticationPipeline` is an ordered list of registered module keys. Each key must resolve to an `AdminAuthenticationStep`. An empty list means no additional steps. `LoginRateLimit` defaults to 10 attempts per normalized email per minute and 10,000 tracked emails. Set `Disabled: true` to turn it off. Limits are per Admin instance.

For a fresh installation, optionally configure an initial administrator:

```go
InitialSuperAdmin: &admin.InitialSuperAdminConfig{
    Email: "admin@example.com", Name: "Initial administrator", Password: initialPassword,
}
```

Admin normalizes the email and hashes the password with Argon2id. Bootstrap creates the protected Super Admin role and administrator atomically. Later starts never overwrite an existing account or reset its password. A conflicting initial email fails startup. Without initial credentials, trusted modules can create an administrator and assign the protected role.

## Provider usage

```go
providers := manager.FindModules[admin.AdminProvider]()
provider, ok := providers["admin"]
if !ok { return errors.New("Admin provider is missing") }
account, err := provider.CreateAdmin(ctx, admin.CreateAdminInput{
    Email: "operator@example.com", Name: "Operator", Password: "temporary-password",
})
if err != nil { return err }
_, err = provider.GetAdmin(ctx, account.ID)
```

Public Admin values contain ID, normalized email, name, active status, and timestamps. They never expose password hashes. List operations use `admin.Page{Offset, Limit}` with a default limit of 50. Negative values are rejected. Administrators start active. `UpdateAdmin` uses pointer fields for partial changes. `ChangePassword` checks the current password. `ResetPassword` is a trusted internal operation and does not send recovery email.

The built-in Admin module also implements the optional `admin.AdminSearchProvider` interface. `SearchAdmins(ctx, query, page)` searches case-insensitive substrings of administrator names and email addresses and returns the page, the filtered total, and an error. Query text is literal, including SQL LIKE wildcard characters. Results keep the same stable creation-time/ID ordering as `ListAdmins`; blank queries return an unfiltered page. The count and page are separate database reads, so concurrent changes can affect their consistency. This optional interface does not change `AdminProvider` or `ListAdmins`, preserving existing provider implementations. A consumer that requires search should discover the interface separately:

```go
searchProviders := manager.FindModules[admin.AdminSearchProvider]()
search, ok := searchProviders["admin"]
if !ok {
    return errors.New("Admin search provider is missing")
}
accounts, total, err := search.SearchAdmins(ctx, "operator", admin.Page{Limit: 25})
```

## JWTs

`GenerateToken(ctx, adminID, admin.TokenOptions{ExpiresIn, Payload})` requires an existing active administrator. A zero duration uses the configured default. `ValidateToken` checks the HS256 signature, issuer, required claims, issue time, and expiration, and returns `TokenClaims` with the dedicated JSON payload.

Cryptographic validation does not query the database and does not establish that an administrator is still active. Check current status and permissions separately. Tokens expire naturally. The module has no session store, refresh token rotation, or revocation list. Roles and permissions are not copied into JWTs. Payloads must be JSON serializable and must not contain passwords, credentials, secrets, or other sensitive data. Payloads are not interpreted as authorization data.

## Authentication extensions

A module implements `admin.AdminAuthenticationStep` and registers under a key in the configured pipeline. Admin resolves every configured key during Setup and executes steps in the configured order. A step returns `StepContinue`, `StepActionRequired`, or `StepDenied`. Invalid results and extension errors fail closed.

An action can include an `ActionKey`, optional `Path`, and optional JSON `Data`. Admin returns these values without interpreting the path or issuing redirects. The result includes an opaque continuation token. Admin stores only its SHA-256 digest. Resume with `ContinueAuthentication(ctx, continuationToken, input)`. Tokens are single-use, extension state and custom payload are preserved, and later actions rotate the token. The initial expiration applies through the entire attempt, including extension execution. Expired attempts are deleted periodically during Run. Pipeline changes invalidate existing attempts.

Trusted modules with another primary credential system can use `BeginAuthentication(ctx, adminID, payload)`. Admin checks active status and executes the configured pipeline. External identity, passkey, and MFA implementations live in other modules.

## Permissions and roles

Administrators can have multiple roles. Effective permissions are the union of permissions granted to those roles. `HasPermission` reads current database state and returns false for inactive or missing administrators. Changes take effect immediately. The module has no role hierarchy, explicit denials, or direct administrator permission grants.

A permission provider returns namespaced definitions:

```go
func (*billingModule) GetAdminPermissionDefinitions() []admin.PermissionDefinition {
    return []admin.PermissionDefinition{{
        Key: "billing.invoices.read", Name: "Read invoices", Description: "View invoices.",
    }}
}
```

Use stable keys based on the registered module key. Admin creates missing rows, updates metadata, rejects conflicts, and retains permissions when a provider is removed. Built-in definitions use the `admin.*` namespace.

The protected Super Admin role implicitly grants every registered permission, including permissions introduced later. It cannot be deleted or renamed, and explicit permission assignment to it is rejected. The last active Super Admin cannot be deleted, deactivated, or stripped of the role. Protecting operations serialize through a database write lock. Use a transactional database with foreign keys enabled.

## Events

When Event is registered, Admin publishes `admin.created`, `admin.updated`, `admin.deleted`, `admin.login.succeeded`, `admin.login.failed`, `admin.password.changed`, `admin.password.reset`, `admin.token.generated`, `admin.role.created`, `admin.role.updated`, `admin.role.deleted`, `admin.role.assigned`, `admin.role.removed`, `admin.permission.assigned`, and `admin.permission.removed`. Events use the Admin registration key as source and pass through the caller context. Publication is fire-and-forget. Payloads contain safe identifiers and low-cardinality failure reasons, never passwords, hashes, access or continuation tokens, secrets, custom payloads, or extension state. Events do not enforce authentication or authorization.

Lattice modules are trusted application components. AdminProvider does not authorize one module against another. Modules that expose functionality to external users must enforce authentication and authorization. Admin does not include HTTP endpoints, middleware, frontend, audit logging, invitations, password recovery, email, MFA, or external identity providers.

## Health check

Admin implements the structural Lattice health interface. Its on-demand probe reads the protected Super Admin role established during initialization and reports unhealthy when storage, schema, or that role is unavailable. It performs no mutation or authentication.
