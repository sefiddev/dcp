#!/usr/bin/env bash
# Copies the PHP SDK, and the post-quantum library it uses on PHP 8.1+, into a plugin or app that ships its own code
# (WordPress plugins cannot run composer): bash vendor-php.sh <dest-dir>. Each SDK file starts with its source's sha256.
# Every copied file stops when it is opened by its own address (no ABSPATH), as WordPress.org asks of each PHP file of a
# plugin; the line goes in right under the namespace, the first place PHP allows it. The SDK's own files also ask
# WordPress to read addresses (wp_parse_url), and the one store that writes files (FileTicketKeys.php) stays out: a
# plugin keeps its keys in the database. The library goes to vendor/, the usual place of other people's code.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
dest="${1:?dest dir}"
(cd "$root/php" && [ -d vendor/paragonie/pqcrypto_compat ] || composer install -q --no-interaction)
pq="$dest/vendor/paragonie/pqcrypto_compat"
mkdir -p "$pq"
guard() { awk '{ print } !done && /^namespace [A-Za-z\\0-9]+;/ { print ""; print "if (!defined(\047ABSPATH\047)) exit;"; done = 1 } END { if (!done) exit 3 }' "$1"; }
for f in Canon.php Crypto.php Server.php Client.php Sig.php; do
  sum=$(shasum -a 256 "$root/php/src/$f" | cut -d' ' -f1)
  { echo "<?php"; echo "// Vendored from github.com/sefiddev/dcp php/src/$f, sha256 $sum. Do not edit here."; guard "$root/php/src/$f" | tail -n +2 | sed "s/parse_url(/wp_parse_url(/g"; } > "$dest/$f"
done
rm -rf "$pq/src" "$dest/pq" # its place until 2026-12-29
cp -R "$root/php/vendor/paragonie/pqcrypto_compat/src" "$pq/src"
cp "$root/php/vendor/paragonie/pqcrypto_compat/composer.json" "$pq/composer.json" # who made it, its licence and what it needs
find "$pq/src" -name '*.php' | while read -r p; do guard "$p" > "$p.new" && mv "$p.new" "$p" || { echo "no namespace in $p" >&2; exit 1; }; done
cp "$root/php/vendor/paragonie/pqcrypto_compat/LICENSE" "$pq/LICENSE" 2>/dev/null || true
v=$(cd "$root/php" && composer show paragonie/pqcrypto_compat 2>/dev/null | awk '/^versions/{print $NF}')
echo "paragonie/pqcrypto_compat $v (ISC), only its src/; loaded on PHP 8.1+ by the plugin's own autoloader" > "$pq/VERSION"
echo "vendored the PHP SDK and pqcrypto_compat $v into $dest"
