# Root CA & TLS Trust Management

[English](./certificate.md) | [简体中文](../../zh/configuration/certificate.md)

Kaguya uses a **single shared local Root Certificate Authority (CA)** for both the HTTPS management API (`api.listen`) and transparent HTTPS/HTTP/2/HTTP/3 MITM (`mitm.enabled: true`).

## Automatic Persistent CA vs Custom `certificate {}`

By default, when `api.listen` or `mitm.enabled: true` is active and `certificate {}` is omitted, Kaguya atomically initializes an ECDSA P-256 Root CA (`CN = Kaguya Local CA`, `O = Kaguya`, 10-year validity) under `$KAGUYA_LOCATION_CACHE/pki/`:

- Public certificate: `/var/lib/kaguya/pki/ca.pem` (`0644`)
- Private key: `/var/lib/kaguya/pki/ca.key` (`0600`)

If the `pki/` directory already exists with missing, unreadable, or expired files, Kaguya refuses to overwrite it silently so devices never lose trust unexpectedly.

To supply an explicit Root CA instead, add `certificate {}`:

```text
certificate {
  ca_cert: '/etc/kaguya/pki/custom-ca.pem'
  ca_key: '/etc/kaguya/pki/custom-ca.key'
}
```

## Offline & Online CLI Commands

Manage files directly on the host with `kaguya ca`:

```sh
sudo kaguya ca generate --name "Kaguya Local CA" --valid-days 3650
sudo kaguya ca info
sudo kaguya ca export --format pem -o kaguya-ca.pem
sudo kaguya ca export --format mobileconfig -o kaguya.mobileconfig
```

Or download and verify remotely over the API (`kaguya` or `kaguya-client`):

```sh
kaguya-client certificate info --api https://192.168.1.1:9080
kaguya-client certificate download --format pem -o kaguya-ca.pem
kaguya-client certificate verify --api https://192.168.1.1:9080 --api-ca kaguya-ca.pem
kaguya-client certificate verify-mitm --api https://192.168.1.1:9080 --api-ca kaguya-ca.pem
```

## Client Installation & Browser Verification

1. **Bootstrap over HTTP or CLI**: When visiting `http://<router-ip>:<api-port>/` in a browser before trusting the CA, Kaguya serves a minimal certificate setup page (no keys or sessions are ever accepted over plain HTTP) offering PEM, DER (`.cer`), and Apple `.mobileconfig` downloads plus SHA-256 fingerprint display.
2. **System trust**:
   - **Linux**: Copy `kaguya-ca.pem` to `/usr/local/share/ca-certificates/kaguya-ca.crt` and run `sudo update-ca-certificates` (or `trust anchor kaguya-ca.pem`). For Chromium/Firefox using NSS, import into `~/.pki/nssdb`.
   - **iOS / iPadOS**: Install `kaguya.mobileconfig`, then enable full trust under *Settings → General → About → Certificate Trust Settings*.
   - **macOS / Windows / Android**: Import into System Keychain / Trusted Root Certification Authorities / User Credentials.
3. **Live challenge verification**: Both the Network Panel Web UI and `certificate verify` / `verify-mitm` mint a short-lived single-use challenge certificate in memory and probe virtual test endpoints (`api.mitm_test_ipv4` / `mitm_test_ipv6`) to prove genuine CA chain trust (distinguishing real root trust from a manual browser certificate warning bypass) and end-to-end MITM interception.
