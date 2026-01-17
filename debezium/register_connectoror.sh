#!/bin/bash
set -e

CONNECT_URL="http://localhost:8083/connectors"

echo "Waiting for Kafka Connect..."
until curl -s http://localhost:8083/connectors >/dev/null; do
  sleep 5
done

echo "Registering Debezium connectors"

curl -X POST \
  -H "Content-Type: application/json" \
  --data @./debezium/crm-connector.json \
  $CONNECT_URL \
  || echo "Connector already exists"
echo "Debezium connector to crm registered"

curl -X POST \
  -H "Content-Type: application/json" \
  --data @./debezium/telemetry-connector.json \
  $CONNECT_URL \
  || echo "Connector already exists"
echo "Debezium connector to telemetry registered"
