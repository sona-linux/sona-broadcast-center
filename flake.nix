{
  description = "Sona Broadcast Center: run a radio show with the keyboard and a screen reader";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { self, nixpkgs }:
    let
      system = "x86_64-linux";
      pkgs = nixpkgs.legacyPackages.${system};
      package = pkgs.callPackage ./package.nix { broadcastSource = self; };
    in
    {
      packages.${system} = {
        default = package;
        # Everything tests/private.sh needs, in one folder for PATH.
        test-tools = pkgs.buildEnv {
          name = "sona-broadcast-test-tools";
          paths = with pkgs; [
            (python3.withPackages (p: [ p.numpy p.pygobject3 p.pyatspi ]))
            bubblewrap dbus ffmpeg-headless pipewire wireplumber pulseaudio xorg-server xdotool openbox at-spi2-core caja icecast
          ];
          ignoreCollisions = true;
          pathsToLink = [ "/bin" "/libexec" "/share" "/lib/girepository-1.0" ];
        };
      };
      # The unit tests of both parts run while they are built.
      checks.${system}.default = package;
    };
}
