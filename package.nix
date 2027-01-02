# Sona Broadcast Center, for Nix.
{ lib, stdenvNoCC, buildGoModule, makeWrapper, wrapGAppsHook3, gobject-introspection, gtk3
, gsettings-desktop-schemas, adwaita-icon-theme, hicolor-icon-theme, shared-mime-info, python3
, ffmpeg-headless, pulseaudio, speechd, broadcastSource ? ./., version ? "0.2.0" }:

let
  python = python3.withPackages (p: [ p.pygobject3 ]);

  # The sound part: the show itself, without a window.
  engine = buildGoModule {
    pname = "sona-broadcast-engine";
    inherit version;
    src = "${broadcastSource}/engine";
    vendorHash = null;      # nothing but Go itself
    env.CGO_ENABLED = 0;
    ldflags = [ "-s" "-w" ];
    nativeBuildInputs = [ makeWrapper ];
    nativeCheckInputs = [ ffmpeg-headless ];
    # pacat and pactl speak with PipeWire, and with PulseAudio too.
    postFixup = ''
      wrapProgram $out/bin/sona-broadcast-engine \
        --prefix PATH : ${lib.makeBinPath [ ffmpeg-headless pulseaudio ]}
    '';
    meta.mainProgram = "sona-broadcast-engine";
  };
in
stdenvNoCC.mkDerivation {
  pname = "sona-broadcast-center";
  inherit version;
  src = broadcastSource;

  nativeBuildInputs = [ makeWrapper wrapGAppsHook3 gobject-introspection python ];
  buildInputs = [ gtk3 gsettings-desktop-schemas ];
  dontBuild = true;
  dontWrapGApps = true;

  doCheck = true;
  checkPhase = ''
    runHook preCheck
    python3 -m unittest discover -s tests -v
    runHook postCheck
  '';

  installPhase = ''
    runHook preInstall
    mkdir -p $out/share/sona-broadcast
    cp -r sona_broadcast $out/share/sona-broadcast/
    find $out/share/sona-broadcast -name __pycache__ -prune -exec rm -rf {} +
    install -Dm644 data/sona-broadcast.desktop $out/share/applications/sona-broadcast.desktop
    install -Dm644 data/sona-broadcast.svg $out/share/icons/hicolor/scalable/apps/sona-broadcast.svg
    install -Dm644 LICENSE $out/share/licenses/sona-broadcast-center/LICENSE
    install -Dm644 README.md $out/share/doc/sona-broadcast-center/README.md
    runHook postInstall
  '';

  # -P: nothing is loaded from the folder it happens to be started in.
  # The last of these: the icons of the buttons, and the list of file types,
  # for a small desktop that has neither.
  postFixup = ''
    makeWrapper ${python}/bin/python3 $out/bin/sona-broadcast \
      "''${gappsWrapperArgs[@]}" \
      --add-flags "-P -m sona_broadcast" \
      --prefix PYTHONPATH : "$out/share/sona-broadcast" \
      --set-default SONA_BROADCAST_ENGINE ${lib.getExe engine} \
      --suffix PATH : ${lib.makeBinPath [ speechd ]} \
      --suffix XDG_DATA_DIRS : ${lib.makeSearchPath "share" [ adwaita-icon-theme hicolor-icon-theme shared-mime-info ]}
  '';

  passthru = { inherit engine; };

  meta = {
    description = "Run a radio show with the keyboard and a screen reader";
    license = lib.licenses.gpl3Plus;
    mainProgram = "sona-broadcast";
    platforms = lib.platforms.linux;
  };
}
