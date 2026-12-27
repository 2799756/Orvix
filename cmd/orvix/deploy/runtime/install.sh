set -eu
umask 077
base="$HOME/.local/share/orvix-hub"
case "${role:-worker}" in
  hub) service=orvix-hub.service ;;
  worker) service=orvix-worker.service ;;
  *) exit 1 ;;
esac
unit="$HOME/.config/systemd/user/$service"
workspace="$HOME/projects/orvix-workspace"
test "$(uname -s)" = Linux
test "$(id -u)" != 0
test ! -e "$base" && test ! -L "$base" || { echo existing; exit 1; }
test ! -e "$unit" && test ! -L "$unit" || { echo existing; exit 1; }
systemctl --user show-environment >/dev/null
mkdir -p "$HOME/.local/share" "$HOME/.config/systemd/user"
if [ "${role:-worker}" = worker ]; then
test ! -e "$workspace" && test ! -L "$workspace" || { echo workspace-exists; exit 1; }
fi
stage=$(mktemp -d "$HOME/.local/share/.orvix-XXXXXXXX")
tar -xf - -C "$stage"
gzip -d "$stage/orvix.gz"
chmod 700 "$stage/orvix"
"$stage/orvix" version >/dev/null
if [ "${role:-worker}" = worker ]; then
  mkdir -p "$HOME/projects"
  mkdir "$workspace"
fi
mv -T "$stage" "$base"
install -m 600 "$base/$service" "$unit"
systemctl --user daemon-reload
systemctl --user enable --now "$service"
systemctl --user is-active --quiet "$service"
if [ "${https:-no}" = yes ]; then
  # Fixed units, no user-controlled executable or interpolated SSH arguments.
  sudo -n /bin/sh -eu <<'ORVIX_TLS'
set -C
umask 022
test ! -e /etc/systemd/system/orvix-https.socket
test ! -e /etc/systemd/system/orvix-https.service
cat > /etc/systemd/system/orvix-https.socket <<'SOCKET'
[Socket]
ListenStream=443
[Install]
WantedBy=sockets.target
SOCKET
cat > /etc/systemd/system/orvix-https.service <<'SERVICE'
[Service]
DynamicUser=yes
NoNewPrivileges=yes
ExecStart=/usr/lib/systemd/systemd-socket-proxyd 127.0.0.1:17837
SERVICE
systemctl daemon-reload
systemctl enable --now orvix-https.socket
ORVIX_TLS
fi
if [ "${linger:-no}" = yes ]; then
  loginctl enable-linger "$(id -un)" </dev/null || sudo -n loginctl enable-linger "$(id -un)" || echo Linger=no
fi
echo orvix-ready
loginctl show-user "$(id -un)" -p Linger || true
