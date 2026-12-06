#!/usr/bin/env bash
set -euo pipefail

GREEN=$(tput setaf 2 2>/dev/null || true)
YELLOW=$(tput setaf 3 2>/dev/null || true)
RED=$(tput setaf 1 2>/dev/null || true)
CYAN=$(tput setaf 6 2>/dev/null || true)
RESET=$(tput sgr0 2>/dev/null || true)

CHECKER_LIB="../checker_lib.sh"

checked=0
failed=0

while IFS= read -r check_script; do
  dir=$(dirname "$check_script")

  cd "$dir"

  if [[ ! -f "$CHECKER_LIB" ]]; then
    echo -e "${RED}Library not found for $dir${RESET}"
    cd - >/dev/null
    failed=$((failed + 1))
    continue
  fi

  # ((x++)) returns 1 when x was 0, which would stop the script under set -e.
  if shellcheck -x "$CHECKER_LIB" "check.sh"; then
    echo -e "${GREEN}$dir is clean!${RESET}"
  else
    echo -e "${RED}Issues found in $dir/check.sh${RESET}"
    failed=$((failed + 1))
  fi

  checked=$((checked + 1))

  cd - >/dev/null
done < <(find . -type f -name "check.sh" | sort)

echo -e "${CYAN}Done! Checked: $checked exercise(s)${RESET}"
if ((failed > 0)); then
  echo -e "${RED}Failed: $failed with issues${RESET}"
  exit 1
else
  echo -e "${GREEN}All clean!${RESET}"
  exit 0
fi
