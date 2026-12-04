{
  pkgs,
  kernel,
  kaguya,
  suite ? kaguya.overrideAttrs (old: {
    pname = "kaguya-kernel-control-suite";
    buildFlags = [ "plugins" "ebpf" "web-assets" ];
    postBuild = (old.postBuild or "") + ''
      # Use the package's generated plugins, BPF objects and build tags.
      export CGO_ENABLED=0
      tags="netgo,osusergo,surge_nodejs,grpcnotrace,$(cat .build_tags)"
      go test -c -tags="$tags" -o control.test ./control
      go test -c -tags="$tags" -o daemon.test ./internal/daemon
      go test -c -tags="$tags" -o clientset.test ./component/clientset
      go test -c -tags="$tags" -o apiserver.test ./internal/apiserver
    '';
    installPhase = ''
      runHook preInstall
      install -Dm755 control.test daemon.test clientset.test apiserver.test -t "$out/bin"
      runHook postInstall
    '';
  }),
}:
let
  tools = (with pkgs; [ suite bash coreutils gnugrep iproute2 nftables util-linux ]) ++ kaguya.runtimeInputs;
  command = pkgs.writeShellScript "kaguya-kernel-control" ''
    set -eu
    export PATH=${pkgs.lib.makeBinPath tools}
    # Loading tun creates /dev/net/tun on devtmpfs before the tests open it.
    for mod in nf_conntrack nf_tables nft_chain_nat ip_set_hash_mac veth tun; do
      ${pkgs.kmod}/bin/modprobe "$mod"
    done
    exec bash ${./kernel-control/run.sh} "$@"
  '';
  runner = import ./ci-microvm.nix { inherit pkgs kernel command; };
in
pkgs.runCommand "kaguya-kernel-control-${kernel.version}" {
  requiredSystemFeatures = [ "kvm" ];
} ''
  run_groups() {
    ${runner}/bin/kaguya-ci-microvm control > control.log 2>&1 &
    control=$!
    ${runner}/bin/kaguya-ci-microvm daemon > daemon.log 2>&1 &
    daemon=$!
    failed=0
    wait "$control" || failed=1
    wait "$daemon" || failed=1
    cat control.log daemon.log
    return "$failed"
  }
  TIMEFORMAT='Kernel-control guests finished in %3R seconds'
  time run_groups
  mkdir "$out"
''
