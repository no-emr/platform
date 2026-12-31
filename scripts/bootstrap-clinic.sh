#!/usr/bin/env bash
# Create a demo record (a personal record by default) and its patient through the platform API, then seed the
# patient with a small linked record in the envelope format: active and suspected
# conditions, labs in mixed units (normalized by NoEMR), a current and a stopped
# medication (brand name with INN), an allergy, a denied symptom and a family
# history item, so every MCP tool has something to return.
#
#   scripts/bootstrap-clinic.sh [options]
#     --name NAME            record or organization name     (default "Demo Record")
#     --org-type TYPE        individual|clinic|hospital|pharmacy|laboratory|care_home|caregiver
#                            (default individual: a personal record holding only this patient)
#     --mrn MRN              patient MRN                     (default "DEMO-0001")
#     --phone E164           also attach a phone identifier to the patient
#     --new                  create a new record even if .dev/clinic.env exists
#     --no-facts             do not seed facts
#
# Needs scripts/dev-up.sh to have run (reads .dev/env). Writes .dev/clinic.env with
# the tenant id, API key and patient id. Re-running reuses the record and patient;
# facts are seeded only when the patient is created. All data here is synthetic.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

ENV_FILE=.dev/env
CLINIC_FILE=.dev/clinic.env

die() { printf 'error: %s\n' "$*" >&2; exit 1; }
log() { printf '==> %s\n' "$*"; }

NAME="Demo Record"
ORG_TYPE=""
MRN="DEMO-0001"
PHONE=""
NEW=0
SEED=1
while [ $# -gt 0 ]; do
  case "$1" in
    --name) NAME=$2; shift 2 ;;
    --org-type) ORG_TYPE=$2; shift 2 ;;
    --mrn) MRN=$2; shift 2 ;;
    --phone) PHONE=$2; shift 2 ;;
    --new) NEW=1; shift ;;
    --no-facts) SEED=0; shift ;;
    -h|--help) sed -n '2,19p' "$0"; exit 0 ;;
    *) die "unknown option $1" ;;
  esac
done

command -v jq >/dev/null || die "jq not found"
[ -f "$ENV_FILE" ] || die "$ENV_FILE missing; run scripts/dev-up.sh first"
# shellcheck disable=SC1090
source "$ENV_FILE"
[ -f .dev/current ] && source .dev/current  # shellcheck disable=SC1091
curl -fsS "$NOEMR_API_URL/health" >/dev/null || die "API not reachable at $NOEMR_API_URL; run scripts/dev-up.sh"

# call METHOD PATH TOKEN [BODY] [IDEMPOTENCY_KEY] -> prints body; fails with the API error on non-2xx
call() {
  local method=$1 path=$2 token=$3 body=${4:-} key=${5:-} out code
  out="$(mktemp)"
  code="$(curl -sS -o "$out" -w '%{http_code}' -X "$method" "$NOEMR_API_URL$path" \
    -H "Authorization: Bearer $token" -H 'Content-Type: application/json' \
    ${key:+-H "Idempotency-Key: $key"} ${body:+--data "$body"})"
  if [ "${code:0:1}" != 2 ]; then
    printf 'error: %s %s -> %s\n' "$method" "$path" "$code" >&2
    cat "$out" >&2; echo >&2
    rm -f "$out"
    exit 1
  fi
  cat "$out"
  rm -f "$out"
}

# --- record ------------------------------------------------------------------
TENANT_ID=""
API_KEY=""
if [ "$NEW" = 0 ] && [ -f "$CLINIC_FILE" ]; then
  # shellcheck disable=SC1090
  source "$CLINIC_FILE"
  TENANT_ID=${NOEMR_TENANT_ID:-}
  API_KEY=${NOEMR_API_KEY:-}
  # The database may have been reset since the file was written
  if [ -n "$TENANT_ID" ] && curl -fsS -o /dev/null "$NOEMR_API_URL/v1/admin/tenants/$TENANT_ID" \
       -H "Authorization: Bearer $NOEMR_OPERATOR_TOKEN"; then
    log "reusing record $TENANT_ID from $CLINIC_FILE (use --new for another)"
  else
    TENANT_ID=""
    API_KEY=""
  fi
fi

if [ -z "$TENANT_ID" ]; then
  log "creating ${ORG_TYPE:-individual} \"$NAME\""
  body="$(jq -nc --arg name "$NAME" --arg org "$ORG_TYPE" \
    '{name:$name, api_key:{label:"dev", scopes:["ingest","read","write"]}}
     + (if $org != "" then {org_type:$org} else {} end)')"
  resp="$(call POST /v1/admin/tenants "$NOEMR_OPERATOR_TOKEN" "$body")"
  TENANT_ID="$(jq -r .tenant.id <<<"$resp")"
  API_KEY="$(jq -r .api_key <<<"$resp")"
  NOEMR_PATIENT_ID=""
fi

# --- patient -----------------------------------------------------------------
log "resolving patient MRN $MRN"
body="$(jq -nc --arg mrn "$MRN" --arg phone "$PHONE" \
  '{identifiers: ([{kind:"mrn", value:$mrn}] + (if $phone != "" then [{kind:"phone", value:$phone}] else [] end)),
    date_of_birth:"1962-04-18", sex:"female"}')"
resp="$(call POST /v1/patients "$API_KEY" "$body")"
PATIENT_ID="$(jq -r .patient_id <<<"$resp")"
CREATED="$(jq -r .created <<<"$resp")"

# --- facts -------------------------------------------------------------------
if [ "$SEED" = 1 ] && [ "$CREATED" = true ]; then
  log "seeding facts"
  facts='{"label":"bootstrap demo record","facts":[
    {"id":"acn_cond_001","fact_type":"FACT_CONDITION","raw_name":"Type 2 diabetes mellitus","assertion":"present","status":"active",
     "data":{"condition_raw":"Type 2 diabetes mellitus","onset_date":"2019-03-01","icd11":"5A11"},
     "tags":["FACT_CONDITION","COND_DIABETES_TYPE2","ORGAN_ENDOCRINE","ASSERT_PRESENT","TEMP_CHRONIC"],"confidence":1},
    {"id":"acn_cond_002","fact_type":"FACT_CONDITION","raw_name":"CKD stage 3","assertion":"present","status":"active",
     "data":{"condition_raw":"Chronic kidney disease stage 3","onset_date":"2025-11-10"},
     "tags":["FACT_CONDITION","COND_CKD_STAGE3","ORGAN_RENAL","ASSERT_PRESENT","TEMP_CHRONIC"],"confidence":0.95,
     "links":[{"target":"acn_lab_001","relationship":"manifested_by"}]},
    {"id":"acn_cond_003","fact_type":"FACT_CONDITION","raw_name":"? diabetic retinopathy - refer ophthalmology","assertion":"possible","status":"unknown",
     "data":{"condition_raw":"diabetic retinopathy","onset_date":"2026-09-01"},
     "tags":["FACT_CONDITION","COND_DM_RETINOPATHY","ORGAN_OPHTHALMIC","ASSERT_SUSPECTED"],"confidence":0.6},
    {"id":"acn_lab_001","fact_type":"FACT_LAB","raw_name":"eGFR 41 mL/min/1.73m2",
     "data":{"test_name":"eGFR","value":41,"unit":"mL/min/1.73m2","collection_date":"2026-09-01","interpretation":"low"},
     "tags":["FACT_LAB","LAB_RENAL_FUNCTION","ORGAN_RENAL"],"confidence":1,"external_codes":{"loinc":"33914-3"}},
    {"id":"acn_lab_002","fact_type":"FACT_LAB","raw_name":"Creatinine 1.5 mg/dL",
     "data":{"test_name":"Creatinine","value":1.5,"unit":"mg/dL","collection_date":"2026-09-01","interpretation":"high"},
     "tags":["FACT_LAB","LAB_RENAL_FUNCTION","ORGAN_RENAL"],"confidence":1},
    {"id":"acn_lab_003","fact_type":"FACT_LAB","raw_name":"HbA1c 58 mmol/mol",
     "data":{"test_name":"HbA1c","value":58,"unit":"mmol/mol","collection_date":"2026-09-01","interpretation":"high"},
     "tags":["FACT_LAB","LAB_GLUCOSE_A1C","ORGAN_ENDOCRINE"],"confidence":1},
    {"id":"acn_med_001","fact_type":"FACT_MEDICATION","raw_name":"Glucophage 500mg PO BID","assertion":"present","status":"active",
     "data":{"drug_name_raw":"Glucophage","drug_name_inn":"metformin","dose_value":500,"dose_unit":"mg","route":"PO","frequency":"BID","start_date":"2019-03-15"},
     "tags":["FACT_MEDICATION","MEDCLASS_BIGUANIDE","ORGAN_ENDOCRINE","TEMP_CURRENT"],"confidence":1,
     "links":[{"target":"acn_cond_001","relationship":"indicated_for"},
              {"target":"acn_lab_001","relationship":"caution_due_to","rationale":"clinician noted: watch with kidney function"}]},
    {"id":"acn_med_002","fact_type":"FACT_MEDICATION","raw_name":"Aspirin 75mg - stopped","assertion":"present","status":"stopped",
     "data":{"drug_name_raw":"Aspirin","drug_name_inn":"acetylsalicylic acid","dose_value":75,"dose_unit":"mg","start_date":"2021-01-10","end_date":"2025-11-10"},
     "tags":["FACT_MEDICATION","MEDCLASS_ANTIPLATELET_ASPIRIN","TEMP_PAST"],"confidence":0.9},
    {"id":"acn_allergy_001","fact_type":"FACT_ALLERGY","raw_name":"Penicillin (rash)","assertion":"present","status":"active",
     "data":{"allergen":"Penicillin","allergen_type":"drug","reaction":"rash","severity":"moderate"},
     "tags":["FACT_ALLERGY","MEDCLASS_PENICILLIN","ASSERT_PRESENT"],"confidence":1},
    {"id":"acn_sym_001","fact_type":"FACT_SYMPTOM","raw_name":"Denies chest pain","assertion":"absent",
     "data":{"symptom_raw":"chest pain","onset":"2026-09-01"},
     "tags":["FACT_SYMPTOM","SYMPTOM_CHEST_PAIN","ASSERT_NEGATED"],"confidence":0.95},
    {"id":"acn_fam_001","fact_type":"FACT_CONDITION","raw_name":"Mother had type 2 diabetes","assertion":"present","subject":"family","status":"unknown",
     "data":{"condition_raw":"type 2 diabetes","family_member":"mother"},
     "tags":["FACT_CONDITION","COND_DIABETES_TYPE2","ASSERT_FAMILY_HISTORY"],"confidence":0.9}
  ]}'
  # The idempotency key makes a re-run after a partial failure safe
  resp="$(call POST "/v1/patients/$PATIENT_ID/facts" "$API_KEY" "$facts" "bootstrap-$PATIENT_ID")"
  log "stored $(jq '.fact_ids | length' <<<"$resp") facts, $(jq '.links_stored' <<<"$resp") links"
elif [ "$CREATED" != true ]; then
  log "patient already existed; facts not re-seeded"
fi

umask 077
mkdir -p .dev
cat > "$CLINIC_FILE" <<EOF
# Generated by scripts/bootstrap-clinic.sh. Local development only.
export NOEMR_TENANT_ID=$TENANT_ID
export NOEMR_API_KEY=$API_KEY
export NOEMR_PATIENT_ID=$PATIENT_ID
EOF

cat <<EOF

Record   $TENANT_ID
Patient  $PATIENT_ID
API key  saved in $CLINIC_FILE (scopes ingest, read, write)

  source .dev/current && source $CLINIC_FILE
  claude mcp add --transport http noemr \$NOEMR_MCP_URL --header "Authorization: Bearer \$NOEMR_API_KEY"
  npx @modelcontextprotocol/inspector                                  # Streamable HTTP, same URL and header
EOF
