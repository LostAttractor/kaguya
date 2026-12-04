{ pkgs ? import <nixpkgs> {}, workspace, kernel ? pkgs.linuxPackages_latest.kernel }:

assert builtins.elem pkgs.stdenv.hostPlatform.system [ "x86_64-linux" "aarch64-linux" ];
assert builtins.isString workspace && pkgs.lib.hasPrefix "/" workspace;

let
  arm64 = pkgs.stdenv.hostPlatform.isAarch64;
  guest = import ./test-microvm-guest.nix { inherit pkgs kernel; };
  runner = pkgs.replaceVars ../scripts/test-microvm-run.py {
    bootConsole = pkgs.lib.optionalString arm64 "keep_bootcon " + "console=ttyS0";
    bwrap = pkgs.lib.getExe pkgs.bubblewrap;
    firecracker = pkgs.lib.getExe' pkgs.firecracker "firecracker";
    kernel = "${guest}/vmlinux";
    closure = "${pkgs.closureInfo { rootPaths = [ pkgs.firecracker ]; }}/store-paths";
    python = pkgs.lib.getExe' pkgs.python3 "python3";
  };
in
pkgs.runCommand "kaguya-test-microvm" {} ''
  install -Dm755 ${runner} "$out/bin/kaguya-test-microvm"
  install -Dm644 ${../scripts/vm_test_result.py} "$out/lib/kaguya-test-microvm/vm_test_result.py"
  mkdir -p "$out/share/kaguya-test-microvm"
  ln -s ${guest}/base.cpio "$out/share/kaguya-test-microvm/base.cpio"
  cp ${pkgs.writeText "workspace" workspace} "$out/share/kaguya-test-microvm/workspace"
  printf 'prefix_rule(pattern=["%s/bin/kaguya-test-microvm", "run"], decision="allow", justification="Run a content-addressed guest in the isolated Kaguya Firecracker runner.")\n' \
    "$out" > "$out/share/kaguya-test-microvm/kaguya-test-microvm.rules"
''
