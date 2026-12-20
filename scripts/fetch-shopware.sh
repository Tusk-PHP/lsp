#!/usr/bin/env bash
# fetch-shopware.sh: install a Shopware 6 shop with four plugins into
# testdata/shopware, the Shopware reference app.
#
# Usage:
#   bash scripts/fetch-shopware.sh          # install from the pinned lock
#   bash scripts/fetch-shopware.sh --lock   # re-resolve the lock after a version change
#
# The shop is the shopware/production template (MIT) at VERSION: Shopware's
# core, storefront, administration and Elasticsearch bundles under vendor/,
# a very large Symfony codebase of its own. The plugins sit in custom/plugins,
# where a shop keeps its own, each checked out at a pinned release and
# required through the template's path repository, as a shop does:
#   - SwagPlatformDemoData (MIT): DAL repositories, criteria and entity writes;
#   - SwagMigrationAssistant (MIT): its own entities and XML service files;
#   - SwagPayPal (MIT): plugin config read through SystemConfigService;
#   - FroshTools (MIT): a community plugin with PHP and XML services.
# No database and no system:install are needed: the shop is read, never run.
#
# testdata/field/locks/shopware/ holds the project's composer.json (the
# template plus the plugins) and the lock made from it.
#
# Needs composer and git (and jq for --lock).

set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib/reference-app.sh"
log() { echo "[fetch-shopware] $*"; }

VERSION="6.7.17.1"
DEST="${REPO_ROOT}/testdata/shopware"
PINNED="${LOCKS_DIR}/shopware"

# name, Composer package, repository and the commit of the pinned release.
PLUGINS=(
  "SwagPlatformDemoData swag/demo-data:2.1.0 https://github.com/shopware/SwagPlatformDemoData.git 635c2287d1255f80adcc7f26bbc963319115ef95"
  "SwagMigrationAssistant swag/migration-assistant:20.0.0 https://github.com/shopware/SwagMigrationAssistant.git 5786d657e8f7893cede74f743a4fb040b2a908ed"
  "SwagPayPal swag/paypal:10.10.1 https://github.com/shopware/SwagPayPal.git 9ab3c1c5598e1e13ce53953840951c9c4f3dc6fe"
  "FroshTools frosh/tools:3.18.0 https://github.com/FriendsOfShopware/FroshTools.git 6c37d6fa74a0b6f8514a78a06c4d124dc168dfa5"
)

need composer git
mkdir -p "${DEST}/custom/plugins" "${DEST}/custom/static-plugins"

# The path repository resolves the plugins from their checkouts, so they come
# first, for --lock and for an install alike.
for plugin in "${PLUGINS[@]}"; do
  read -r name _ repo sha <<<"${plugin}"
  git_checkout "${repo}" "${sha}" "${DEST}/custom/plugins/${name}"
done

if [[ "${1:-}" == "--lock" ]]; then
  need jq
  log "resolving shopware/production ${VERSION}"
  tmp="$(mktemp -d)"
  composer create-project "shopware/production:${VERSION}" "${tmp}/project" --no-install \
    --no-scripts --no-plugins --no-interaction --quiet
  # Symfony Flex would apply recipes from their main branch at install time,
  # which no lock pins; the shop's own config isn't what's read here.
  requires="$(printf '%s\n' "${PLUGINS[@]}" | awk '{print $2}' \
    | jq -R 'split(":") | {key: .[0], value: .[1]}' | jq -s from_entries)"
  jq --argjson plugins "${requires}" '
    .require += $plugins
    | .config["allow-plugins"] |= with_entries(.value = false)
  ' "${tmp}/project/composer.json" > "${DEST}/composer.json"
  rm -rf "${tmp}"
  rm -f "${DEST}/composer.lock"
  composer update --working-dir "${DEST}" --no-interaction --no-progress --no-install \
    --no-scripts --no-plugins --ignore-platform-reqs --quiet
  mkdir -p "${PINNED}"
  cp "${DEST}/composer.json" "${DEST}/composer.lock" "${PINNED}/"
fi

cp "${PINNED}/composer.json" "${PINNED}/composer.lock" "${DEST}/"
composer_install "${DEST}" --no-scripts --no-plugins
# The project's composer.json states no PHP version (core asks for ~8.2);
# 8.4 matches the PHP the CI jobs run.
pin_php "${DEST}" "8.4"
log "done"
