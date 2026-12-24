#!/bin/sh
# The program every stage passes with. There's no real program the tester can run (it checks answers taken from
# the MCP specification instead), so this is the last stage's reference solution, run with plain python3.
# The tester runs this when CODECRAFTERS_REPOSITORY_DIR points at this folder.
PYTHONSAFEPATH=1 PYTHONPATH="$(dirname "$0")" exec python3 -m app.main "$@"
