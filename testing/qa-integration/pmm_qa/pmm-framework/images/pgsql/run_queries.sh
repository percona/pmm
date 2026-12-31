#!/bin/sh

## Running Queries
while true
do
  su postgres bash -c 'psql -d contrib_regression -f /load.sql'
  su postgres bash -c 'psql -d sbtest1 -f /load.sql'
  sleep 30
done
