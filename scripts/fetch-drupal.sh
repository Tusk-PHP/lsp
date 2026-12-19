#!/usr/bin/env bash
# fetch-drupal.sh: install Drupal CMS with its starter site template into
# testdata/drupal, the Drupal reference app.
#
# Usage:
#   bash scripts/fetch-drupal.sh          # install from the pinned lock
#   bash scripts/fetch-drupal.sh --lock   # re-resolve the lock after a version change
#
# Drupal CMS (https://new.drupal.org/drupal-cms, GPL-2.0-or-later) is the
# starting point Drupal recommends: the drupal/cms project template on Drupal
# 11, laid out like a real site with core in web/core, contrib modules in
# web/modules/contrib and themes in web/themes/contrib. The template alone
# installs core; its starter site template (drupal/drupal_cms_starter) brings
# the widely used contrib modules a site starts with: ECA, Canvas, Metatag,
# Pathauto, Simple Sitemap, Gin and the rest. No database is needed: the site
# is read, never installed.
#
# testdata/field/locks/drupal/ holds the project's composer.json (the
# drupal/cms template at VERSION plus the starter) and the lock made from it.
#
# Needs composer (and jq for --lock).

set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib/reference-app.sh"
log() { echo "[fetch-drupal] $*"; }

VERSION="2.3.1"
DEST="${REPO_ROOT}/testdata/drupal"
PINNED="${LOCKS_DIR}/drupal"

need composer
mkdir -p "${DEST}"

if [[ "${1:-}" == "--lock" ]]; then
  need jq
  log "resolving drupal/cms ${VERSION}"
  tmp="$(mktemp -d)"
  composer create-project "drupal/cms:${VERSION}" "${tmp}/project" --no-install --no-scripts \
    --no-plugins --no-interaction --quiet
  # Drush stays (every site has it, and contrib modules ship Drush commands).
  # Of the plugins, only the installer paths and the scaffold shape the
  # site: the recipe unpacker
  # and site template helper would rewrite composer.json at install time. The
  # scaffold's .dockerignore is made from the template's own .gitignore, which
  # isn't kept.
  jq --arg v "${VERSION}" '
    del(.extra["drupal-scaffold"]["file-mapping"][".dockerignore"])
    | .require["drupal/drupal_cms_starter"] = $v
    | .config["allow-plugins"] |= with_entries(
        .value = (.key == "composer/installers" or .key == "drupal/core-composer-scaffold"))
  ' "${tmp}/project/composer.json" > "${DEST}/composer.json"
  rm -rf "${tmp}"
  rm -f "${DEST}/composer.lock"
  composer update --working-dir "${DEST}" --no-interaction --no-progress --no-install \
    --no-scripts --ignore-platform-reqs --quiet
  mkdir -p "${PINNED}"
  cp "${DEST}/composer.json" "${DEST}/composer.lock" "${PINNED}/"
fi

cp "${PINNED}/composer.json" "${PINNED}/composer.lock" "${DEST}/"
# Plugins stay on: composer/installers puts core and the contrib modules
# under web/, and the scaffold adds web/index.php and the rest of the docroot.
composer_install "${DEST}" --no-scripts
# The project's composer.json states no PHP version (core asks for >=8.3);
# 8.4 matches the PHP the CI jobs run.
pin_php "${DEST}" "8.4"
log "done"
