#!/usr/bin/env bash
# Deploys the beytenzorg-api and beytenzorg-frontend container apps into the
# existing shared Container Apps environment (asset-tracker-env).
set -euo pipefail
cd "$(dirname "$0")"
set -a; source .env; set +a

REGISTRY_ARGS=(--registry-server "$ACR_LOGIN" --registry-username "$ACR_USER" --registry-password "$ACR_PASSWORD")
SCALE_ARGS=(--min-replicas 1 --max-replicas 1)

create_or_update() {
  local name="$1" image="$2"
  shift 2
  if az containerapp show -n "$name" -g "$AZURE_RESOURCE_GROUP" >/dev/null 2>&1; then
    echo "== removing existing $name =="
    az containerapp delete -n "$name" -g "$AZURE_RESOURCE_GROUP" --yes -o none
  fi
  echo "== creating $name =="
  az containerapp create -n "$name" -g "$AZURE_RESOURCE_GROUP" \
    --environment "$ENV_ID" --image "$image" "${REGISTRY_ARGS[@]}" "${SCALE_ARGS[@]}" "$@"
}

API_ENV=("PORT=8080" "TOKEN_SECRET=$TOKEN_SECRET" "DATABASE_URL=$DATABASE_URL")
# R6 Challonge (v2.1, api-key auth): when the api key exists in infra/.env, pass
# it to the API so the real bracket adapter is active (otherwise the add action
# fails with a clear error — never a fake add). CHALLONGE_COMMUNITY (D56) is the
# club's community permalink; without it every call fails fast, so pass it too.
if [[ -n "${CHALLONGE_API_KEY:-}" ]]; then
  API_ENV+=("CHALLONGE_API_KEY=$CHALLONGE_API_KEY")
fi
if [[ -n "${CHALLONGE_COMMUNITY:-}" ]]; then
  API_ENV+=("CHALLONGE_COMMUNITY=$CHALLONGE_COMMUNITY")
fi

create_or_update beytenzorg-api "$ACR_LOGIN/beytenzorg-api:latest" \
  --target-port 8080 --ingress external --cpu 0.5 --memory 1.0Gi \
  --env-vars "${API_ENV[@]}"

API_FQDN=$(az containerapp show -n beytenzorg-api -g "$AZURE_RESOURCE_GROUP" \
  --query properties.configuration.ingress.fqdn -o tsv)
echo "API_FQDN=$API_FQDN"

create_or_update beytenzorg-frontend "$ACR_LOGIN/beytenzorg-frontend:latest" \
  --target-port 3000 --ingress external --cpu 0.5 --memory 1.0Gi \
  --env-vars "BACKEND_INTERNAL_URL=https://$API_FQDN"

FRONT_FQDN=$(az containerapp show -n beytenzorg-frontend -g "$AZURE_RESOURCE_GROUP" \
  --query properties.configuration.ingress.fqdn -o tsv)
echo "DEPLOY_DONE"
echo "API_URL=http://$API_FQDN"
echo "FRONTEND_URL=http://$FRONT_FQDN"
