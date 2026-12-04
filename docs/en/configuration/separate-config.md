# Modular Configuration (`include {}`)

[English](./separate-config.md) | [简体中文](../../zh/configuration/separate-config.md)

Split large `.kaguya` configurations across multiple files using the top-level `include {}` block:

```text
# /etc/kaguya/config.kaguya
include {
  config.d/*.kaguya
  nodes/subscriptions.kaguya
}

global {
  wan_interface: auto
  log_level: info
}
```

## Path Resolution & Security

- All included files must end with `.kaguya` and pass the same ownership/permission checks as the entry configuration file (`0600` recommended; files writable by group/others are rejected).
- Relative paths and globs resolve relative to the **entry configuration file's directory** (`/etc/kaguya`), and must remain below it unless written as an explicit absolute path.
- Globs expand in deterministic lexical order; circular includes fail validation.

## Section Merge Rules

Each included file must contain valid top-level sections (`node {}`, `group {}`, `routing {}`, etc. — bare rules outside a section wrapper are invalid):

| Section(s) | Merge Behavior |
| --- | --- |
| `global`, `api`, `observability`, `certificate`, `mitm` | Singleton options; duplicate keys across files are rejected |
| `subscription`, `node`, `group`, `client`, `plugins` | Concatenated across files; duplicate named entries/instances are rejected |
| `routing` | `rule_set`, `policy`, and `interface` blocks merge across files (each name/binding declared once); ordered `use` / rules in anonymous mode concatenate in include order |

Validate merged configurations before reloading with:

```sh
sudo kaguya validate -c /etc/kaguya/config.kaguya
```

Ready-to-use drop-in fragments (`10-api-and-moon.kaguya`, `20-dns-plugins.kaguya`, `30-mitm-and-surge.kaguya`, `40-advanced-groups.kaguya`) are provided under [`examples/config.d/`](../../../examples/README.md).
