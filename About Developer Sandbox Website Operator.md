# Developer Sandbox Website Operator

A Kubernetes operator that deploys static websites from Git repositories on OpenShift.

## Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                         User                                    │
│                           │                                     │
│                           ▼                                     │
│              ┌────────────────────────┐                         │
│              │  EphemeralEnvironment  │  (Custom Resource)      │
│              │  ─────────────────────  │                         │
│              │  gitRepo: github.com/..│                         │
│              │  branch: main          │                         │
│              │  replicaCount: 1       │                         │
│              │  ttlMinutes: 60        │                         │
│              │  refreshTrigger: "1"   │                         │
│              └──────────┬─────────────┘                         │
│                         │                                       │
│                         ▼                                       │
│              ┌─────────────────────┐                            │
│              │     Controller      │  (Watches & Reconciles)    │
│              └──────────┬──────────┘                            │
│                         │                                       │
│         ┌───────────────┼───────────────┐                       │
│         ▼               ▼               ▼                       │
│  ┌────────────┐  ┌────────────┐  ┌────────────┐                │
│  │ Deployment │  │  Service   │  │   Route    │                │
│  │ ─────────  │  │ ─────────  │  │ ─────────  │                │
│  │ init: git  │  │ ClusterIP  │  │ TLS/HTTPS  │                │
│  │ nginx:serve│  │ port: 80   │  │ External   │                │
│  └────────────┘  └────────────┘  └────────────┘                │
│                                         │                       │
│                                         ▼                       │
│                                  https://your-site.apps...      │
└─────────────────────────────────────────────────────────────────┘
```

## Components

| File | Purpose |
|------|---------|
| `api/v1alpha1/ephemeralenvironment_types.go` | Defines the CRD schema (Spec & Status fields) |
| `internal/controller/ephemeralenvironment_controller.go` | Reconciliation logic - creates Deployment, Service, Route |
| `cmd/main.go` | Entry point - starts the controller manager |
| `config/crd/` | Generated CRD YAML manifests |
| `config/rbac/` | RBAC permissions for the controller |
| `config/samples/` | Example CR to deploy your website |

## How It Works

1. **You apply a CR:**
   ```yaml
   apiVersion: developer.example.com/v1alpha1
   kind: EphemeralEnvironment
   metadata:
      labels:
         app.kubernetes.io/name: developer-sandbox-website-operator
         app.kubernetes.io/managed-by: kustomize
      name: sample-website-staging
   spec:
      gitRepo: https://github.com/cajieh/sample-website.git
      branch: staging
      replicaCount: 1
      ttlMinutes: 60
      refreshTrigger: "1" 
   ```

2. **Controller sees it and creates:**
   - **Deployment**: Pod with init container (clones repo) + nginx (serves files)
   - **Service**: Exposes the deployment internally
   - **Route**: Exposes externally with HTTPS

3. **Status is updated:**
   ```yaml
   status:
     phase: Ready
     url: https://sample-website-namespace.apps.cluster.com
     createdAt: 2026-06-12T10:00:00Z
   ```

4. **When you update `refreshTrigger`:**
   - Controller detects the change
   - Triggers rolling restart
   - New pods clone latest code from Git

5. **When TTL expires:**
   - Controller auto-deletes the environment

## Key Features

| Feature | How |
|---------|-----|
| Deploy from Git | Init container runs `git clone` |
| Serve static files | Nginx container serves `/usr/share/nginx/html` |
| HTTPS | OpenShift Route with TLS edge termination |
| Refresh on demand | Change `refreshTrigger` to pull latest code |
| Auto-expiry | TTL-based cleanup after `ttlMinutes` |
| Owner references | Deleting CR cleans up all resources |

## Usage

### Install the CRD

```bash
make install
```

### Run the Controller

```bash
make run
```

### Deploy a Website

```bash
kubectl apply -f config/samples/developer_v1alpha1_ephemeralenvironment.yaml
```

### Check Status

```bash
kubectl get ephemeralenvironments
```

### Refresh After Code Changes

```bash
kubectl patch ephemeralenvironment sample-website \
  --type merge -p '{"spec":{"refreshTrigger":"'$(date +%s)'"}}'
```

### Health Checks

```bash
curl http://localhost:8081/healthz
curl http://localhost:8081/readyz
```

## Custom Resource Definition

### Spec Fields

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `gitRepo` | string | Yes | - | HTTPS URL of the Git repository |
| `branch` | string | Yes | - | Git branch to deploy |
| `replicaCount` | int32 | No | 1 | Number of pods (1-10) |
| `ttlMinutes` | int32 | No | 60 | Time-to-live before auto-deletion |
| `refreshTrigger` | string | No | - | Change to trigger redeployment |

### Status Fields

| Field | Type | Description |
|-------|------|-------------|
| `phase` | string | Current state: Pending, Deploying, Ready, Expired |
| `url` | string | External URL to access the website |
| `createdAt` | string | Timestamp when environment was provisioned |
