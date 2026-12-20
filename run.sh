#!/usr/bin/env bash

set -e
go run ./src -out contact_import.csv
python3 upload.py
