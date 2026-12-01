# terraform-provider-synclayer

An unofficial Terraform provider for **SyncLayer** home gateways. The provider
is scoped to the manufacturer and its resource is namespaced by product
(`synclayer_sxep200w` for the SXEP200W GPON gateway). It drives the device's
local web management REST API (`/api/v1/...`) so the gateway's settings can be
managed as code through one Terraform resource.

> **Status: pre-1.0 / experimental.** Interfaces and resource schemas may change
> without notice, and the provider has not yet been validated against many
> firmware revisions. Pin the version (`~> 0.2.0`) and try it on a non-critical
> device first.

> The provider authenticates against the same endpoint the web UI uses. Field
> names and behaviours may differ between firmware revisions.

## Requirements

* Terraform >= 1.0
* Go >= 1.26 (only to build the provider)
* Network access to the device management interface

## Building

```sh
make build            # produces ./terraform-provider-synclayer
make install          # installs it into ~/.terraform.d/plugins
make test             # unit tests
```

A Nix flake is provided for a reproducible toolchain:

```sh
nix develop
```

## Provider configuration

```hcl
terraform {
  required_providers {
    synclayer = {
      source = "usabarashi/synclayer"
    }
  }
}

provider "synclayer" {
  host     = "http://192.168.0.1"
  username = "admin"
  password = var.device_password
}
```

All arguments can be supplied through environment variables:

| Argument   | Environment variable  | Default                 |
| ---------- | --------------------- | ----------------------- |
| `host`     | `SYNCLAYER_HOST`      | *(required)*            |
| `username` | `SYNCLAYER_USERNAME`  | `admin`                 |
| `password` | `SYNCLAYER_PASSWORD`  | *(required)*            |
| `insecure` | –                     | `false`                 |
| `timeout`  | –                     | `30` (seconds)          |

> **Security note:** the web UI obfuscates credentials before sending them, but
> the transport itself is plain HTTP. Only use this provider on a trusted LAN.

## Resources

The device is managed as **one resource**, `synclayer_sxep200w`. It carries
every setting the provider manages, grouped with a prefix that names the page
they belong to (`lan_`, `wifi_`, `firewall_`, ...), plus list blocks for the
objects the device stores in lists (`wifi_radio`, `wifi_ssid`,
`port_forwarding`, `static_route`, `static_route_ipv6`, `reserved_ip`,
`packet_filtering`, `port_triggering`).

Configure only what you want to manage: an unconfigured attribute keeps the
value the device reports. Entries a list no longer names are removed from the
device, while entries it never named (rules created in the web UI, the factory
packet filter rules) are left untouched. WiFi radio and SSID blocks are fixed
slots: removing one disables the slot; it cannot be deleted.
Destroying the resource removes it from state and leaves the device as it is.

## Data sources

| Data source                  | Description                              |
| ---------------------------- | ---------------------------------------- |
| `synclayer_sxep200w_system`  | Model, serial number and firmware version |

## Example

```hcl
data "synclayer_sxep200w_system" "this" {}

resource "synclayer_sxep200w" "gateway" {
  lan_dhcp_active = true

  port_forwarding {
    service_type        = "SSH"
    ip_address          = "192.168.0.10"
    protocol            = "tcp"
    local_port_start    = 22
    local_port_end      = 22
    external_port_start = 2222
    external_port_end   = 2222
  }

  reserved_ip {
    mac_address = "AA:BB:CC:DD:EE:FF"
    ip_address  = "192.168.0.20"
    device_name = "nas"
  }
}

output "firmware" {
  value = data.synclayer_sxep200w_system.this.software_version
}
```

More examples live in [`examples/`](./examples) and the resource reference is
[`docs/resources/sxep200w.md`](./docs/resources/sxep200w.md).

### Upgrading from the per-page resources

Earlier 0.1.x releases exposed one resource per settings page
(`synclayer_sxep200w_port_forwarding`, `synclayer_sxep200w_lan`, ...). Those
types are gone. Take a secure backup of the Terraform state first, then detach
the old resources **without destroying them**:

```sh
backup=$(mktemp) || exit 1
terraform state pull > "$backup" && test -s "$backup" || {
  echo "State backup failed; stopping before state rm" >&2
  exit 1
}
echo "State backed up to $backup"
terraform state rm synclayer_sxep200w_port_forwarding.ssh
terraform state rm synclayer_sxep200w_lan.main
# ...one per old resource address
```

Replace the old resource blocks with one `synclayer_sxep200w` resource and
update the provider constraint to `~> 0.2.0`. A `~> 0.1.0` pin still selects the
old provider, which does not know this resource. Load the new provider before
importing:

```sh
terraform init -upgrade
terraform import synclayer_sxep200w.gateway sxep200w
```

Detaching from state and importing are the no-write steps. The import reads the
device's singleton settings; it does not adopt list entries. The first apply
writes the list entries the configuration declares: an entry whose identity
matches a device object is updated in place, while objects the configuration
does not name are left alone. Inspect `terraform plan` before applying.

Packet filter rules are the exception to in-place adoption: their identity is
the address family and priority. Ownership is the key tracked in Terraform
state, not proof of who created the current rule, so a rule replaced out of band
at a tracked key looks like an edit. An occupied priority whose key is not in
state is refused; choose a free priority or remove the old rule in the device
web UI before applying.

Running `terraform destroy` with the old configuration switches settings off
(destroys have device side effects there), so use `state rm` rather than
`destroy` when retiring the old resources.

## A note on the API

Authentication is a two step challenge/response:

1. `GET /api/v1/gateway/users/login/auth` returns a per-session `web_key`.
2. `POST /api/v1/gateway/users/login` accepts a `password` derived as
   `base64("HS\x0e" + user + "\x0e" + hex(PBKDF2-HMAC-SHA512(password, web_key, 2048, 32)))`.

The returned `accessToken` is then sent as the `Access-Token` header on every
request. The provider re-authenticates transparently when the token expires.
The DDNS password uses a separate AES-128-CBC envelope keyed with the first 16
characters of the access token; both schemes are reproduced in
`internal/synclayer/crypto.go`.

## License

MIT
