---
title: Sign-In and the API
description: The web UI and API listener, identity providers, local accounts, roles, and tokens
weight: 4
---

The `api` block turns on the web UI, the JSON API, and browser sign-in. `listen` is the address they share. `publicURL` is the address browsers use. Users sign in to local accounts. They can also sign in through an OpenID Connect provider:

```yaml
api:
  listen: ":8080"
  publicURL: https://gpsu.example.com
  oidc:
    issuer: https://auth.example.com/application/o/gpsu/
    name: Authentik
    clientID: gpsu-web
    clientSecretFile: /run/secrets/oidc/client-secret
    cli:
      - issuer: https://auth.example.com/application/o/gpsu-cli/
        clientID: gpsu-cli
  roles:
    admins: [gpsu-admins]
    operators: [gpsu-operators]
    viewers: [gpsu-viewers]
```

## Identity provider

gpsu keeps the identity provider in its database. Browsers sign in through its confidential web client. Its redirect URI is `<publicURL>/auth/callback`. The provider's `name` labels its button on the sign-in page. That button sits beside the local password form. The owner always signs in with a local password.

Admins set, change, or remove the provider under Settings › Sign-in. `gpsu provider` and `/api/v1/provider` do the same. A personal API token works for both. Each change reaches sign-in at once. gpsu checks that each issuer answers before it saves anything. The client secret is encrypted with the seal key. `--client-secret-vault` names it in Vault instead. gpsu never shows it again. A change to the groups mapped to a role takes effect at each user's next sign-in. A new issuer signs out every user of the provider and ends their tokens. So does removing the provider. Their subjects come from the old provider. Someone at a new provider could otherwise sign in as one of them. Local accounts keep their logins. The web UI asks to confirm a new issuer or a removal. `gpsu provider set` needs `--yes` for a new issuer. `gpsu provider remove` needs it too.

The `oidc` and `roles` blocks are imported once. The first time gpsu starts with its database, it copies the provider into it. A client secret from a file is encrypted with the seal key. Without a seal key, gpsu doesn't start. A client secret named in Vault stays named in Vault. gpsu reads it at each start. A provider the database already has stays as it is. gpsu ignores both blocks after that. It logs a warning at each start until they are removed.

## Local accounts

A local account signs in with a username and password at `/auth/login`. It needs no identity provider. Local sign-in is always on. Local accounts suit a homelab without a provider. They also keep an admin able to sign in while the provider is down. gpsu keeps them in its database. Admins add them on the Users page. A username has lowercase letters, digits, dots, dashes, and underscores. Its subject in gpsu is `local:<username>`. No identity provider may claim that subject. A local account's role is the one set on its page. A password has at least 15 characters.

Adding an account gives a one-time setup link. gpsu shows it once. It works for 24 hours. The new user opens it and sets a password. That signs them in. An admin can make a reset link on the user's page. The old password works until the link is used. Using it ends every other login and token of the user. A user changes their own password on My account. That ends their other logins. gpsu keeps only each link's SHA-256 and each password's Argon2id hash. Backups carry the accounts with their hashes. A restored account keeps its password.

Accounts listed under `api.local.users` are imported once. The first time gpsu starts with its database, it copies each account into it. Each account keeps its username and password. Its role becomes the one set in gpsu. An account the database already has stays as it is. gpsu ignores the list after that. It logs a warning at each start until the list is removed. Manage the accounts on the Users page from then on. Changing a hash file or a hash in Vault no longer changes a password.

```yaml
api:
  local:
    users:
      - username: breakglass
        role: admin
        passwordHashFile: /run/secrets/gpsu/breakglass-hash
```

`passwordHashFile` names a file that holds an Argon2id hash of the password. The file never holds the password itself. `passwordHashVault` names a key in Vault instead. `gpsu password hash` makes the hash. At a terminal it asks for the password twice without showing it. Otherwise it reads the first line of standard input.

## The owner

One admin owns gpsu. The owner signs in with a local password, so they can still get in when the identity provider is down. Other admins can't change the owner's role or disable them. They can't make the owner a reset link or revoke the owner's logins and tokens either. The owner keeps their own role and stays enabled until they hand ownership over.

When gpsu starts without an owner, its only enabled admin with a local password becomes the owner. With no such admin, or more than one, gpsu prints a setup code in its log. The sign-in page then offers Set up gpsu. That page takes the code and makes an admin account with a local password that owns gpsu. Each start prints a new code until setup is done. The code then stops working.

The owner hands it over on another admin's page under Users. The new owner must be an enabled admin with a local password. The API does the same with `POST /api/v1/users/{subject}/owner` from a signed-in browser. A backup whose owner isn't such an admin is not restored.

An owner who lost their password runs `gpsu owner reset` on gpsu's host. It reads the configuration file `gpsu serve` uses and changes the same database. `gpsu serve` can keep running. The command enables the owner and gives them the admin role. It then prints a one-time link that sets a new password. The link works for 24 hours. Using it signs out the owner's other logins and tokens. The audit log records the reset. The command never creates or upgrades a database. Without an owner, it points to the setup code in gpsu's log. In a container, run it in the container. The image keeps gpsu at `/gpsu`. An example is `docker compose exec gpsu /gpsu owner reset`.

## Failed sign-ins

After five failed sign-ins in a row, a username waits 30 seconds before its next attempt. After that the wait doubles after each failure up to 15 minutes. Unknown usernames wait the same way. They also take as long to refuse as known ones. Neither the wait nor the timing therefore reveals which usernames exist. The log names a refused username only when it names an account. A mistyped username may be a password. Behind a reverse proxy, `trustedProxies` lists the proxy addresses whose `X-Forwarded-For` header gpsu trusts to name the client.

## Roles

gpsu records each user at their first browser sign-in. The `roles` block maps the identity provider's `groups` claim to the role a user starts with:

| Role | What it may do |
|---|---|
| Viewer | See status and history |
| Operator | Everything a viewer may do plus overriding fans |
| Admin | Everything an operator may do plus managing users and reading the audit log |

An admin can set a different role for a user in gpsu. That role wins over their groups. An admin can also disable a user. Every change applies to the user's next request. gpsu refuses any change that would leave no enabled admin.

## Capabilities

Each role also has capabilities such as building dashboards or creating API tokens. Viewers and operators start locked down. Viewers see shared dashboards and chart the last 24 hours. Operators also build their own dashboards and chart 30 days. Admins turn capabilities on or off for viewers and operators at `/api/v1/access`. Admins always have every capability. gpsu checks capabilities on every request. The API therefore refuses whatever the web UI hides.

## Command line and API tokens

Command-line tools sign in with the device flow through the public `cli` clients. They send their access tokens as bearer tokens. A user must have signed in with a browser at least once first. A local account's command-line tools use a personal API token in `GPSU_TOKEN` instead.

Users whose role may create personal API tokens can make them for scripts. An operator's token only reads unless an admin lets it act with the operator role. An admin's tokens act with the admin role. A token's secret is shown once. A token expires within a year. It cannot create tokens or change users.

Users can see and end each of their logins. Signing out everywhere ends every login and token issued before it.

## Overrides

An override lasts up to a day. The `overrides` block sets another limit from `1h` to `168h`. Admins may lower it on the Defaults tab of Settings but never raise it. The same tab picks the durations override forms offer. It also picks the lifetimes offered for API tokens and how early a token's end stands out.

```yaml
overrides:
  longest: 24h
```
