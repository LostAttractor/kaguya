# shellcheck shell=bash
# SPDX-License-Identifier: AGPL-3.0-only
set -euo pipefail

[[ ${1:-} == audit ]]
cd /tmp
out=build/ebpf-audit
mkdir -p "$out/static" scripts
install -m755 "${audit_script:?}" scripts/ebpf-audit.sh
install -m755 /input/kaguya-ebpf-audit "$out/kaguya-ebpf-audit"
cp /input/static/tproxy_reference_bpfel.o "$out/static/"
cp /input/.kaguya-ebpf-audit-output "$out/"

status=0
# The reference object calls bpf_skb_ct_lookup and bpf_ct_release.
{ modprobe nf_conntrack && EBPF_AUDIT_PHASE=run bash scripts/ebpf-audit.sh; } 2>&1 |
    tee "$out/run.log" || status=$?
cd "$out"
# Keep the original host build in the artifact. Return only guest diagnostics.
zip -qr /tmp/guest-diagnostics.zip . -x 'static/*' kaguya-ebpf-audit .kaguya-ebpf-audit-output
archive=/tmp/guest-diagnostics.zip
checksum=$(sha256sum "$archive")
printf '\nKAGUYA_AUDIT_ZIP %s %s\n' "$(stat -c %s "$archive")" "${checksum%% *}"
base64 -w 3072 "$archive" | sed 's/^/KAGUYA_AUDIT_DATA /'
echo KAGUYA_AUDIT_END
exit "$status"
