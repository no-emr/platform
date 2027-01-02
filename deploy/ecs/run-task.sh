#!/usr/bin/env bash
# Runs one Fargate task to completion and fails unless it exits 0. Terraform
# calls it for the database setup and the migration on each deploy.
#   run-task.sh <task definition ARN>
# Reads AWS_REGION, CLUSTER, SUBNETS (comma-separated), SECURITY_GROUP and
# ASSIGN_PUBLIC_IP from the environment.
set -euo pipefail
td="$1"
name="${td##*/}"
arn="$(aws ecs run-task --region "$AWS_REGION" --cluster "$CLUSTER" --task-definition "$td" \
  --launch-type FARGATE --count 1 \
  --network-configuration "awsvpcConfiguration={subnets=[$SUBNETS],securityGroups=[$SECURITY_GROUP],assignPublicIp=$ASSIGN_PUBLIC_IP}" \
  --query 'tasks[0].taskArn' --output text)"
[ -n "$arn" ] && [ "$arn" != None ] || { echo "$name: the task did not start" >&2; exit 1; }
echo "$name: running ${arn##*/}"
aws ecs wait tasks-stopped --region "$AWS_REGION" --cluster "$CLUSTER" --tasks "$arn"
read -r code reason < <(aws ecs describe-tasks --region "$AWS_REGION" --cluster "$CLUSTER" --tasks "$arn" \
  --query 'tasks[0].[containers[0].exitCode, stoppedReason]' --output text)
if [ "$code" != 0 ]; then
  echo "$name: failed (exit $code: $reason); logs in CloudWatch under /ecs/" >&2
  exit 1
fi
echo "$name: done"
