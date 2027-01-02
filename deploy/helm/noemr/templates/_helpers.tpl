{{- define "noemr.name" -}}noemr{{- end -}}

{{- define "noemr.fullname" -}}
{{- if contains "noemr" .Release.Name -}}{{ .Release.Name | trunc 50 | trimSuffix "-" }}{{- else -}}{{ printf "%s-noemr" .Release.Name | trunc 50 | trimSuffix "-" }}{{- end -}}
{{- end -}}

{{- define "noemr.labels" -}}
app.kubernetes.io/name: noemr
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version }}
{{- end -}}

{{- define "noemr.selector" -}}
app.kubernetes.io/name: noemr
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end -}}

{{- define "noemr.image" -}}
{{ .root.Values.image.registry }}/platform-{{ .service }}:{{ .root.Values.image.tag | default .root.Chart.AppVersion }}
{{- end -}}

{{- define "noemr.serviceAccount" -}}
{{- if .Values.serviceAccount.create -}}{{ default (include "noemr.fullname" .) .Values.serviceAccount.name }}{{- else -}}{{ default "default" .Values.serviceAccount.name }}{{- end -}}
{{- end -}}

{{- define "noemr.secretName" -}}
{{- default (printf "%s-secrets" (include "noemr.fullname" .)) .Values.secrets.existingSecret -}}
{{- end -}}

{{- define "noemr.fileStorage" -}}
{{- if eq (.Values.config.STORAGE_BACKEND | default "file") "file" -}}true{{- end -}}
{{- end -}}

{{- define "noemr.bundledDB" -}}
{{- if .Values.postgresql.enabled -}}true{{- end -}}
{{- end -}}

{{- define "noemr.dbName" -}}{{ include "noemr.fullname" . }}-postgresql{{- end -}}

{{/* Checks that stop an install that cannot work */}}
{{- define "noemr.validate" -}}
{{- if and (not (include "noemr.bundledDB" .)) (not .Values.secrets.existingSecret) (not .Values.secrets.values.database_url) -}}
{{- fail "set secrets.existingSecret, or secrets.values.database_url for a trial install, or postgresql.enabled" -}}
{{- end -}}
{{- if and (include "noemr.bundledDB" .) .Values.secrets.values.database_url -}}
{{- fail "postgresql.enabled makes database_url: leave secrets.values.database_url empty" -}}
{{- end -}}
{{- if and (include "noemr.bundledDB" .) (ne (.Values.config.DB_AUTH | default "password") "password") -}}
{{- fail "postgresql.enabled signs in with a password: set config.DB_AUTH=password" -}}
{{- end -}}
{{- if and (eq .Values.config.VAULT_PROVIDER "local") (not .Values.secrets.existingSecret) (not .Values.secrets.values.vault_local_kek) -}}
{{- fail "VAULT_PROVIDER=local needs vault_local_kek in the Secret" -}}
{{- end -}}
{{- if and (include "noemr.fileStorage" .) (eq .Values.persistence.accessMode "ReadWriteOnce") (or (gt (int .Values.api.replicas) 1) (gt (int .Values.processor.replicas) 1)) -}}
{{- fail "STORAGE_BACKEND=file with a ReadWriteOnce volume allows one replica per service: use s3 or gcs, or a ReadWriteMany volume" -}}
{{- end -}}
{{- if and (not (include "noemr.fileStorage" .)) (not .Values.config.STORAGE_BUCKET) -}}
{{- fail "STORAGE_BACKEND s3 or gcs needs config.STORAGE_BUCKET" -}}
{{- end -}}
{{- end -}}

{{/* Secret files: mounted at /run/secrets, read through <SETTING>_FILE */}}
{{- define "noemr.secretEnv" -}}
{{- range $key, $setting := .Values.secrets.keys }}
- name: {{ $setting }}_FILE
  value: /run/secrets/{{ $key }}
{{- end }}
{{- end -}}

{{/* With the bundled database, database_url comes from its Secret and the
     rest from the platform Secret */}}
{{- define "noemr.secretVolume" -}}
{{- if include "noemr.bundledDB" . }}
- name: secrets
  projected:
    defaultMode: 0440
    sources:
      - secret:
          name: {{ include "noemr.secretName" . }}
          optional: true
          items:
            {{- range $key, $_ := .Values.secrets.keys }}
            {{- if ne $key "database_url" }}
            - { key: {{ $key }}, path: {{ $key }} }
            {{- end }}
            {{- end }}
      - secret:
          name: {{ include "noemr.dbName" . }}
          items:
            - { key: database_url, path: database_url }
{{- else }}
- name: secrets
  secret:
    secretName: {{ include "noemr.secretName" . }}
    defaultMode: 0440
{{- end }}
{{- end -}}

{{/* With the bundled database the migration is not a hook (the database is
     not there yet when hooks run): services wait until it has run */}}
{{- define "noemr.waitForMigrations" -}}
{{- if include "noemr.bundledDB" .root }}
initContainers:
  - name: wait-for-migrations
    image: {{ include "noemr.image" (dict "root" .root "service" "migrate") }}
    imagePullPolicy: {{ .root.Values.image.pullPolicy }}
    command: ["/bin/sh", "-c"]
    args:
      - until /app/migrate status >/tmp/status 2>/dev/null && ! grep -q ' pending$' /tmp/status; do echo "waiting for migrations"; sleep 5; done
    securityContext: {{- toYaml .root.Values.securityContext | nindent 6 }}
    envFrom:
      - configMapRef:
          name: {{ include "noemr.fullname" .root }}-config
    env:
      - name: SERVICE_NAME
        value: migrate
      {{- include "noemr.secretEnv" .root | trim | nindent 6 }}
    resources: {{- toYaml .root.Values.migrate.resources | nindent 6 }}
    volumeMounts:
      - { name: secrets, mountPath: /run/secrets, readOnly: true }
      - { name: tmp, mountPath: /tmp }
{{- end }}
{{- end -}}
