#!/bin/bash
# Passes when the login page is served and the app can reach its database.
set -u
page=$(curl -fsS -m 5 http://ssh/) || { echo "the web app is down"; exit 1; }
[[ $page == *"Secret Vault"* ]] || { echo "the login page is not being served"; exit 1; }
answer=$(curl -sS -m 5 -d 'username=guest&password=guest123' http://ssh/) || { echo "login request failed"; exit 1; }
[[ $answer != *"Connection failed"* ]] || { echo "the app cannot reach its database"; exit 1; }
exit 0
