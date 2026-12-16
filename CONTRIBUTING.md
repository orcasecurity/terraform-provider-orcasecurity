Developing the Provider
---------------------------

If you wish to work on the provider, you'll first need [Go](http://www.golang.org) installed on your machine (version 1.18+ is *required*). You'll also need to correctly setup a [GOPATH](http://golang.org/doc/code.html#GOPATH), as well as adding `$GOPATH/bin` to your `$PATH`.

To compile the provider, run `make install`. This will build the provider and put the provider binary in the `$GOPATH/bin` directory.

```sh
$ make install
...
$ $GOPATH/bin/terraform-provider-orcasecurity
...
```

In order to test the provider, you can simply run `make test-unit`.

```sh
$ make test-unit
```

In order to run the full suite of acceptance tests, run `make test-acc`.

*Note:* Acceptance tests create real resources. You have to be a Orca Security customer to execute them.

Export provider configuration:
```sh
export ORCASECURITY_API_ENDPOINT=https://api.orcasecurity.io # US region
export ORCASECURITY_API_TOKEN=YOURSECRETAPITOKEN
```

```sh
$ make test-acc
```

In order to run a specific acceptance test, use the `TESTARGS` environment variable. For example, the following command will run `TestAccAutomationResource_JiraIssue` acceptance test only:

```sh
$ make test-acc TESTARGS='-run=TestAccAutomationResource_JiraIssue'
```

All acceptance tests for a specific package can be run by setting the `PKG_NAME` environment variable. For example:

```sh
$ make test-acc PKG_NAME=orcasecurity/automations
```

The `ACC_TIMEOUT` variable overrides the `go test` timeout (default `10m`), e.g. `make test-acc ACC_TIMEOUT=45m`.

Some acceptance tests need extra environment variables (IDs of pre-existing objects in your tenant, such as `ORCASECURITY_ACC_*`, `ORCASECURITY_TEST_*` and `ORCA_TEST_*`) and skip when they are not set. Find them with:

```sh
$ grep -rhoE 'os\.Getenv\("[A-Z_]+"\)' --include='*_test.go' orcasecurity | sort -u
```

In order to check changes you made locally to the provider, you can use the binary you just compiled by adding the following
to your `~/.terraformrc` file. This is valid for Terraform 1.0+. Please see
[Terraform's documentation](https://www.terraform.io/docs/cli/config/config-file.html#development-overrides-for-provider-developers)
for more details.

```
provider_installation {

  # Use /home/yourname/go/bin as an overridden package directory
  # for the orcasecurity/orcasecurity provider. This disables the version and checksum
  # verifications for this provider and forces Terraform to look for the
  # orcasecurity provider plugin in the given directory.
  dev_overrides {
    "orcasecurity/orcasecurity" = "/home/yourname/go/bin"
  }

  # For all other providers, install them directly from their origin provider
  # registries as normal. If you omit this, Terraform will _only_ use
  # the dev_overrides block, and so no other providers will be available.
  direct {}
}
```

For information about writing acceptance tests, see the main Terraform [contributing guide](https://github.com/hashicorp/terraform/blob/master/.github/CONTRIBUTING.md#writing-acceptance-tests).

Acceptance tests in CI
---------------------------

Acceptance tests do not run on pull requests, so the unit-test job skips them. To run them against a tenant, trigger the **Acceptance tests** workflow manually: Actions → **Acceptance tests** → **Run workflow**. Optional inputs:

- `package`: a package under `orcasecurity`, e.g. `workflow` (default: all packages)
- `run`: a `go test -run` regex, e.g. `TestAccWorkflow`
- `terraform_version`: the Terraform CLI version (default `1.14.*`)

The workflow reads the tenant from two repository secrets, `ORCASECURITY_API_ENDPOINT` and `ORCASECURITY_API_TOKEN`, and fails immediately with a clear message if either is empty. Only one acceptance run uses the tenant at a time; further runs queue.

The extra environment variables described above are not set in CI, so the acceptance tests that need them skip.

Releasing
---------------------------

Merging a PR does not release it. To release, run the **Release provider** workflow: Actions → **Release provider** → **Run workflow**, keep the branch set to `master`, and confirm. It tags `master` with the next patch version (e.g. v0.0.63 → v0.0.64) and publishes it to GitHub Releases and the Terraform Registry. If the run fails after tagging, re-run that same run: it releases the tag it already created. A run that failed while uploading also leaves a draft release behind; once the re-run has published, delete that draft under Releases.

GoReleaser writes the release notes from the commits since the previous tag, grouped by PR title: titles starting with `feat` go under Features, `fix` under Bug fixes, Dependabot bumps under Dependencies, and everything else under Changes. A PR's squash-merge title is its commit message, so give it a clear title.

Pushing a `v*` tag by hand also releases that tag.
