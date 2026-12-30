# Backup and disaster recovery

`cpictl backup create` writes everything needed to rebuild a Cloud Integration tenant into one
archive. The pipeline uploads it to S3 or Azure Blob Storage, and the storage's lifecycle rules
rotate it. `backup diff` compares backups with each other or with the tenant, `backup verify`
checks an archive, and `backup restore` puts it back ([Restore](#restore)).

```bash
cpictl backup create --dir ./backups --schedule-folders     # nightly
cpictl backup verify backups/daily/cpi-backup_mytenant_2026-10-17T02-00-00Z.tar.gz
cpictl backup diff backups/daily/<yesterday>.tar.gz backups/daily/<today>.tar.gz
cpictl backup diff backups/daily/<today>.tar.gz              # against the tenant now (metadata only)
cpictl backup restore backups/daily/<today>.tar.gz --dry-run --plan-file restore-plan.md
```

## What a backup contains

| Content | In the archive | Restorable |
|---------|----------------|------------|
| Integration packages | `packages/<pkg>/package.json` | yes; packages from Discover (`mode` READ_ONLY) are copied from Discover again |
| Artifacts (flows, script collections, message and value mappings) | `packages/<pkg>/<id>.zip`, as the tenant exports them; **not** for standard packages (READ_ONLY): there only id and version, marked `"skipped": "standard content"` in index.json | yes; standard content is copied from Discover |
| Externalised parameters | `packages/<pkg>/<id>.parameters.json`, also of standard content and of an artifact whose download failed | yes |
| Partner Directory (string and binary parameters) | `partner-directory/` (the pd snapshot layout) | yes |
| What is deployed, in which version and status (with `--cells` also on integration cells) | `runtime/deployed.json` | yes: deploy again what was running |
| Credentials (user, OAuth2, secure parameters) | `security/credentials.yml`: metadata and one environment variable per secret | **the secrets come from your vault** (below) |
| Keystore | `security/keystore.json` (metadata), `security/certs/*.pem` (certificates) | certificates yes; key pairs **regenerated** (below); `sap_*` entries are SAP's |
| Access policies | `security/access-policies.json` | yes |
| Number ranges | `tenant/number-ranges.json` (with the current value) | yes: restore the counter, or numbers repeat |
| Variables, data stores, JMS queues | `tenant/*.json`: **names only** | the content is runtime data and not backed up |

Two more files describe the archive:
- **`manifest.json`:** tenant, time, cpictl version, counts, warnings, and the SHA-256 of every
  file.
- **`index.json`:** what a comparison needs: versions and checksums of artifacts and parameters,
  the deployed state, credential and keystore metadata, Partner Directory checksums.

### Secrets and private keys

The tenant API never returns passwords, client secrets or private keys, so no backup can contain
them.

- **Credentials:** `security/credentials.yml` has every credential with its metadata and an
  environment variable for the secret (`CPI_SECRET_USER_ERP_USER`, `CPI_SECRET_OAUTH2_GRAPH`,
  ...). Keep the secrets in a vault (Azure Key Vault, AWS Secrets Manager, your CI's secret
  store). On restore, set the variables from the vault and run
  `cpictl credentials apply --file credentials.yml`. The backup tells you exactly which secrets
  you need; the vault is their backup.
- **Key pairs, SSH keys and PGP secret keys** are in `credentials.yml` too, with the variables they are read
  from (`CPI_SECRET_KEYPAIR_<ALIAS>` with `_PASSWORD`, `CPI_SECRET_PGP_<KEYID>` with `_PASSPHRASE`). Keep the
  originals in the vault ([vault.md](vault.md)), and the restore imports them. A private key generated on the
  tenant cannot leave it: generate it again and have it signed (`keystore generate-key-pair`, `csr`,
  `upload-chain`; the backed-up certificate shows subject and issuer); partners that trust the old certificate
  then need the new one.
- **Certificates** (`restore: certificate`) are restored from `security/certs/`.

### Secrets from a vault (pipeline)

The vault holds the secrets and keys; CPI keeps a copy. A pipeline reads the vault, puts each value into the
variable `credentials.yml` names, and `cpictl credentials apply` (or `backup restore`) writes them to CPI.
Everything for that is in **[vault.md](vault.md)**:
- what can come from a vault (credentials, secure parameters, key pairs, SSH keys, PGP secret keys);
- the rules that keep the values out of logs;
- examples for Azure Key Vault (GitHub Actions, Azure DevOps), AWS Secrets Manager, HashiCorp Vault (GitLab)
  and Google Secret Manager;
- the nightly coverage check and rotation.

### Packages only

`--content-only` backs up packages, artifacts and parameters and reads nothing else of the tenant, for a quick backup
before a change (`--packages Orders --content-only`). It is no disaster recovery backup: `index.json` says
`contentOnly`, and `backup diff` then compares packages and artifacts only.

### Not backed up

- Message processing logs, JMS message contents, data store entries and variable values
  (runtime data).
- API Management, Trading Partner Management (B2B), Event Mesh.
- SAP's own keystore entries (`sap_*`).

### While SAP blocks the artifact download

SAP disabled the download of single artifacts (SAP Note 3869706). cpictl then reads them from the export of their
package. SAP refuses to export a package that contains a **draft**, so one draft keeps every artifact of its package
out of the backup: the manifest names the drafts and the run exits with 7. Save drafts as a version before the
backup runs; keep Git as the source of truth.

`--previous <archive>` closes most of the gap: an artifact SAP refuses is taken from that earlier backup of the same
tenant when its version, last change and configured parameters are still the same (`reusedFrom` in index.json, no
warning). Pass the last backup every time, reused artifacts are carried on. Still missing, with a warning: the drafts,
and artifacts changed since in a package that has a draft. In a Git repository `cpictl snapshot --incremental` does the
same. Run either often (every hour costs a few reads per artifact) so that a change is saved before the next draft.

## Exit codes

- **`backup create`:**
  - 0: complete.
  - 7: the archive was written, but something could not be read (the manifest's `warnings`;
    for example a role missing on the service key). Pipelines should alert on 7.
  - An area the tenant doesn't offer (for example secure parameters on Cloud Foundry) is listed
    as `unavailable` and is not a warning.
  - Standard content is not a warning either: SAP refuses to export "configure only" content, and a
    restore copies it from Discover. The manifest counts it (`standardContentArtifacts`,
    `standardContentPackages`).
- **`backup verify`:** 5 when a checksum, a file or an artifact zip is wrong, or the backup was
  incomplete.
- **`backup diff`:** 0. With `--fail-on-change`, 5 when something changed.

The service key needs read access to design time, runtime, security material and the Partner
Directory (role collections `PI_Integration_Developer` + `PI_Administrator`, or the matching
role templates of an API service key).

## Storage and rotation

cpictl writes the archive; the pipeline uploads it with the cloud's own CLI (OIDC or managed
identity, no keys in the pipeline). `--schedule-folders` puts the archive into `daily/`,
`weekly/` (Sundays) or `monthly/` (the 1st). Lifecycle rules then keep each folder for its own
time, and nothing in the pipeline deletes backups.

### GitHub Actions to S3

```yaml
name: cpi-backup
on:
  schedule: [{cron: "17 2 * * *"}]
  workflow_dispatch: {}
permissions: {id-token: write, contents: read}
jobs:
  backup:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - run: curl -sSL "https://github.com/cpars-innovation/cpicli/releases/download/v${V}/cpictl_v${V}_linux_amd64.tar.gz" | tar xz --strip-components=1 "cpictl_v${V}_linux_amd64/cpictl"
        env: {V: "0.22.0"}   # pin the cpictl version
      - name: Backup
        env:
          CPICTL_TMN_HOST: ${{ vars.CPI_HOST }}
          CPICTL_OAUTH_HOST: ${{ vars.CPI_OAUTH_HOST }}
          CPICTL_OAUTH_CLIENTID: ${{ secrets.CPI_CLIENT_ID }}
          CPICTL_OAUTH_CLIENTSECRET: ${{ secrets.CPI_CLIENT_SECRET }}
        run: |
          ./cpictl backup create --dir backups --schedule-folders --cells
          ./cpictl backup verify backups/*/*.tar.gz
      - uses: aws-actions/configure-aws-credentials@v4
        with: {role-to-assume: "${{ vars.BACKUP_ROLE_ARN }}", aws-region: eu-central-1}
      - run: aws s3 cp backups/ s3://my-cpi-backups/prod/ --recursive
```

Pin the cpictl version; the release assets are named `cpictl_v<version>_<os>_<arch>.tar.gz`.

S3 lifecycle (keep 14 days, 8 weeks, 12 months):

```json
{"Rules": [
  {"ID": "daily",   "Status": "Enabled", "Filter": {"Prefix": "prod/daily/"},   "Expiration": {"Days": 14}},
  {"ID": "weekly",  "Status": "Enabled", "Filter": {"Prefix": "prod/weekly/"},  "Expiration": {"Days": 56}},
  {"ID": "monthly", "Status": "Enabled", "Filter": {"Prefix": "prod/monthly/"}, "Expiration": {"Days": 365}}
]}
```

### Azure DevOps to Blob Storage

```yaml
schedules:
  - cron: "17 2 * * *"
    branches: {include: [main]}
    always: true
steps:
  - script: |
      ./cpictl backup create --dir backups --schedule-folders --cells
      ./cpictl backup verify backups/*/*.tar.gz
    env:
      CPICTL_TMN_HOST: $(CPI_HOST)
      CPICTL_OAUTH_HOST: $(CPI_OAUTH_HOST)
      CPICTL_OAUTH_CLIENTID: $(CPI_CLIENT_ID)
      CPICTL_OAUTH_CLIENTSECRET: $(CPI_CLIENT_SECRET)
  - task: AzureCLI@2
    inputs:
      azureSubscription: cpi-backup            # service connection (workload identity)
      scriptType: bash
      scriptLocation: inlineScript
      inlineScript: az storage blob upload-batch --auth-mode login --account-name mycpibackups -d backups --destination-path prod -s backups
```

Azure lifecycle management policy:

```json
{"rules": [
  {"name": "daily",   "enabled": true, "type": "Lifecycle", "definition": {"filters": {"blobTypes": ["blockBlob"], "prefixMatch": ["backups/prod/daily/"]},   "actions": {"baseBlob": {"delete": {"daysAfterModificationGreaterThan": 14}}}}},
  {"name": "weekly",  "enabled": true, "type": "Lifecycle", "definition": {"filters": {"blobTypes": ["blockBlob"], "prefixMatch": ["backups/prod/weekly/"]},  "actions": {"baseBlob": {"delete": {"daysAfterModificationGreaterThan": 56}}}}},
  {"name": "monthly", "enabled": true, "type": "Lifecycle", "definition": {"filters": {"blobTypes": ["blockBlob"], "prefixMatch": ["backups/prod/monthly/"]}, "actions": {"baseBlob": {"delete": {"daysAfterModificationGreaterThan": 365}}}}}
]}
```

### Recommendations

- **Immutable storage:** turn on S3 Object Lock (compliance mode) or Azure immutable blob storage
  (time-based retention) for the retention period, so a compromised pipeline or account cannot
  delete or change backups. Give the pipeline write-only access (`s3:PutObject` /
  `Storage Blob Data Contributor` without delete).
- **Encryption at rest:** S3 SSE-KMS or Azure customer-managed keys. The archive contains
  Partner Directory values and parameters, so restrict who can read the bucket.
- **Copy to another region or account** (S3 replication, Azure object replication) for a
  regional outage.
- **Back up before every transport** to production too, not only nightly.
- **Monitor:** alert when the nightly job fails or exits 7, and when no backup arrived in the
  last 26 hours.
- **Drift:** `cpictl backup diff <last>.tar.gz --fail-on-change` in the morning shows what
  changed on production since the night, outside of transports.

## Restore

`cpictl backup restore` puts a backup back into a tenant: the same one after a loss, or a new one
after a disaster. Always run it with `--dry-run` first and keep the plan:

```bash
cpictl backup restore nightly.tar.gz --dry-run --plan-file restore-plan.md     # review, nothing changes
export CPI_SECRET_USER_ERP_USER=...                                            # secrets from your vault
cpictl backup restore nightly.tar.gz --confirm --plan-file restore-report.md
```

**What it restores**, in this order:

| Area (`--only`) | What happens |
|-----------------|--------------|
| `packages` | missing packages are created from `package.json`; standard packages from Discover (`READ_ONLY`) are a manual step: copy them from Discover, then run the restore again |
| `artifacts` | every artifact zip is uploaded where the tenant's content differs; a missing one is created. The tenant's designtime version stays; a new artifact gets the backup's version. Running artifacts keep running until the deploy step |
| `parameters` | externalised parameters are set where they differ |
| `partner-directory` | string and binary parameters are created or updated (never deleted) |
| `credentials` | a credential whose secret variable is set (`credentials.yml`) is created or updated with it; one without it stays as it is, or, when missing, is a manual step naming the variable |
| `certificates` | missing certificates are imported from `security/certs/`; key pairs and SSH keys are manual steps (their private keys never left the tenant) |
| `access-policies` | missing policies are created, missing artifact references added |
| `number-ranges` | missing ranges are created; an existing counter is only ever raised to the backup's value, never lowered (numbers already issued would repeat) |
| `deploy` | what `runtime/deployed.json` lists is deployed again, script collections and mappings before flows: artifacts not running, and those this restore changed. Artifacts that were in error at backup time are left out; artifacts on integration cells are manual steps |

- **Nothing is deleted.** Content the backup does not have stays on the tenant.
- **Idempotent.** A second run changes nothing, except credentials whose secret is set: the tenant
  cannot tell whether a secret is the same, so it is written again.
- **Safe to start.** The archive is verified first; a damaged one is refused. A restore that writes
  needs `--confirm`.
- **Partial.** `--only artifacts,parameters --packages 'SD_*'` restores part of it.
- **Into another tenant.** The plan notes when the backup is from another tenant; a disaster restore
  into a new tenant is the same command with that tenant's profile.

**The plan** (`--plan-file`): Markdown with a checklist of the manual steps first, then one table
per area. A `.json` name writes the JSON result instead. With `--output json`, the same result goes
to stdout. Without `--dry-run`, the file is the report of what was done.

**Limits:**
- The backup holds designtime content. If an older version was running at backup time, the restore
  deploys the designtime version; the plan says so for those artifacts.
- Message logs, JMS messages, data store entries and variable values are runtime data, not in the
  backup (the plan lists them as information).
- Exit codes: 0 restored; 7 some steps failed (listed in the result and the plan); 2 without
  `--confirm`; 5 for a damaged archive.

## Still to come

Optional client-side encryption of the archive (off by default).
