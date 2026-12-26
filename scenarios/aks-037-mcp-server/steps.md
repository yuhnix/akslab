# Steps

## Run the server

An AI model can only read and write text. To *do* something it needs tools. The **Model Context
Protocol**, MCP, is the common language for that: a server says which tools it has, an assistant
calls them, and the server gives the result back as text.

Read the server first; it is about 130 lines. Each tool is one request to the Kubernetes API.
Notice that it decides nothing about permissions. It uses the service account of its Pod, and
Kubernetes decides.

This is a small server to learn from. Microsoft's own `aks-mcp` has many more tools, and runs on
your computer with your own permissions.

**Done when** the server runs.

### Commands

```bash
kubectl -n akslab-app get configmap assistant -o jsonpath='{.data.server\.py}' | less
```

```bash
kubectl apply -f - <<'EOF'
apiVersion: apps/v1
kind: Deployment
metadata:
  name: mcp
  namespace: akslab-app
  labels:
    app.kubernetes.io/name: mcp
spec:
  replicas: 1
  selector:
    matchLabels:
      app.kubernetes.io/name: mcp
  template:
    metadata:
      labels:
        app.kubernetes.io/name: mcp
    spec:
      serviceAccountName: mcp
      automountServiceAccountToken: true
      enableServiceLinks: false
      terminationGracePeriodSeconds: 5
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
        runAsGroup: 1000
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: app
          image: mcr.microsoft.com/azurelinux/base/python@sha256:1c2474330800aa8e2d29a823d4efbf55100360284a5823dd5fd74a14c10d6c37
          command: [python3, -u, /code/server.py]
          env:
            - name: NAMESPACE
              value: "akslab-app"
          ports:
            - name: http
              containerPort: 8080
          readinessProbe:
            httpGet:
              path: /healthz
              port: http
            periodSeconds: 5
            timeoutSeconds: 3
            failureThreshold: 2
          resources:
            requests:
              cpu: 20m
              memory: 48Mi
            limits:
              cpu: 500m
              memory: 128Mi
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: [ALL]
          volumeMounts:
            - name: code
              mountPath: /code
            - name: tmp
              mountPath: /tmp
      volumes:
        - name: code
          configMap:
            name: assistant
        - name: tmp
          emptyDir: {}
---
apiVersion: v1
kind: Service
metadata:
  name: mcp
  namespace: akslab-app
spec:
  selector:
    app.kubernetes.io/name: mcp
  ports:
    - name: http
      port: 8080
      targetPort: 8080
EOF
```

```bash
kubectl -n akslab-app rollout status deployment mcp
```

## Let it look

The server runs, but each tool answers *forbidden*. Now decide what an assistant needs in order to
answer questions: see Pods and Deployments, read their logs, and read events.

Think about what you leave out. Reading *Secrets* would give it every password, and an assistant
passes on what it reads. Creating Pods seems harmless, but a new Pod can use any Secret in the
namespace. And a `Role` works in one namespace, where a `ClusterRole` could open the whole cluster.

**Done when** the server may look in this namespace, and can change nothing.

### Commands

```bash
kubectl apply -f - <<'EOF'
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: look-around
  namespace: akslab-app
rules:
  - apiGroups: [""]
    resources: [pods, pods/log, events]
    verbs: [get, list]
  - apiGroups: [apps]
    resources: [deployments]
    verbs: [get, list]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: look-around
  namespace: akslab-app
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: look-around
subjects:
  - kind: ServiceAccount
    name: mcp
    namespace: akslab-app
EOF
```

```bash
kubectl auth can-i list pods -n akslab-app --as system:serviceaccount:akslab-app:mcp
kubectl auth can-i list secrets -n akslab-app --as system:serviceaccount:akslab-app:mcp
```

## Keep strangers out

Whoever can reach the server can use its tools. This server asks nobody who they are. So decide who
can reach it: only Pods with the label `role: assistant`, in this namespace.

A server for a whole company needs more: MCP describes signing in with OAuth, so that everybody uses
the tools with their own permissions. For one team in one namespace a closed door is a good
start.

**Done when** only Pods with that label can reach the server.

### Commands

```bash
kubectl apply -f - <<'EOF'
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: mcp
  namespace: akslab-app
spec:
  podSelector:
    matchLabels:
      app.kubernetes.io/name: mcp
  policyTypes: [Ingress]
  ingress:
    - from:
        - podSelector:
            matchLabels:
              role: assistant
      ports:
        - port: 8080
EOF
```

## Ask a question

Time to try it. This Job plays the assistant. It says hello, asks which tools there are, and calls
`list_pods`. Because of its label it may reach the server. The log shows the conversation.

Do you use an assistant with MCP, such as GitHub Copilot in VS Code or Claude Code? Then connect it. The
port-forward uses your own access to the cluster, so the server stays closed for others. Add a
server of type `http` with the address `http://localhost:8080/mcp`, and ask: *is the web shop healthy?*

**Done when** the Job `assistant` got the Pods of the web shop as an answer.

### Commands

```bash
kubectl apply -f - <<'EOF'
apiVersion: batch/v1
kind: Job
metadata:
  name: assistant
  namespace: akslab-app
spec:
  backoffLimit: 1
  template:
    metadata:
      labels:
        role: assistant
    spec:
      automountServiceAccountToken: false
      restartPolicy: Never
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: assistant
          image: mcr.microsoft.com/azurelinux/base/python@sha256:1c2474330800aa8e2d29a823d4efbf55100360284a5823dd5fd74a14c10d6c37
          command: [python3, -u, /code/client.py, list_pods]
          resources:
            requests: {cpu: 20m, memory: 48Mi}
            limits: {cpu: 500m, memory: 128Mi}
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: [ALL]
          volumeMounts:
            - name: code
              mountPath: /code
      volumes:
        - name: code
          configMap:
            name: assistant
EOF
```

```bash
kubectl -n akslab-app wait --for=condition=complete job/assistant --timeout=90s
kubectl -n akslab-app logs job/assistant
```

For your own assistant, as long as this command runs:

```bash
kubectl -n akslab-app port-forward service/mcp 8080:8080
```

## Allow one action

The team likes it, and asks for one thing more: the assistant may restart the web shop. The server
already has the tool `restart_deployment`. It is even in the list the assistant sees. But so far
Kubernetes refuses it. That is the point: the list of tools is information, the role is the
lock.

A restart is a small change to the Deployment, so it needs `patch`. With `resourceNames` you allow
that for one Deployment. Do realise what you give: `patch` can change more than a restart does.
The tool only restarts, so the two together form the agreement.

Most assistants ask their user before they call a tool that changes something. Leave that on.

**Done when** the server may change `webshop`, and no other Deployment.

### Commands

```bash
kubectl apply -f - <<'EOF'
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: restart-webshop
  namespace: akslab-app
rules:
  - apiGroups: [apps]
    resources: [deployments]
    resourceNames: [webshop]
    verbs: [patch]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: restart-webshop
  namespace: akslab-app
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: restart-webshop
subjects:
  - kind: ServiceAccount
    name: mcp
    namespace: akslab-app
EOF
```

Try it on the web shop, and on the server itself, which Kubernetes refuses:

```bash
kubectl -n akslab-app port-forward service/mcp 8080:8080 >/dev/null & sleep 3
for app in webshop mcp; do
  curl -s http://localhost:8080/mcp -H 'Content-Type: application/json' \
    -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"restart_deployment","arguments":{"deployment":"'$app'"}}}'
  echo
done
kill %1
```
