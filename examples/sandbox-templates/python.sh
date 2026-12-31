#!/bin/sh
# Python with what data and tests need. sh python.sh <project-id>
exec norix sandbox template build --project "$1" --name python-tools --from python \
  --memory-mb 1024 --disk-mb 2048 --allow @python \
  --run "pip install --no-cache-dir --root-user-action=ignore numpy pandas requests pytest" \
  --run "python -c 'import numpy, pandas, requests, pytest'"
