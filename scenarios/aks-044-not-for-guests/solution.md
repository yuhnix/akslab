# Solution: Not for Guests

## Idea

An assistant cannot keep a secret. Whoever may ask questions can find a way to get what is
in the index, and an instruction such as "do not talk about salaries" is a request to the
model, not a lock. So the assistant for guests gets an index in which the salaries do not
exist.

| Wish | Setting |
|---|---|
| Does not know them at all | an index of its own, with only `documents-public` |
| Not even after a mistake | a network policy: only `assistant` reaches `index` |

## Steps

```bash
kubectl apply -f - <<'EOF'
apiVersion: apps/v1
kind: Deployment
metadata:
  name: public-index
  namespace: akslab-app
  labels:
    app.kubernetes.io/name: public-index
spec:
  replicas: 1
  selector:
    matchLabels:
      app.kubernetes.io/name: public-index
  template:
    metadata:
      labels:
        app.kubernetes.io/name: public-index
    spec:
      automountServiceAccountToken: false
      enableServiceLinks: false
      terminationGracePeriodSeconds: 5
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
        runAsGroup: 1000
        fsGroup: 1000
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: app
          image: mcr.microsoft.com/azurelinux/base/python@sha256:1c2474330800aa8e2d29a823d4efbf55100360284a5823dd5fd74a14c10d6c37
          command: [python3, -u, /code/index.py]
          env:
            - name: EMBEDDING
              value: "sentences-2026"
          ports:
            - name: http
              containerPort: 8080
          readinessProbe:
            httpGet:
              path: /healthz
              port: http
            periodSeconds: 5
            timeoutSeconds: 4
            failureThreshold: 2
          resources:
            requests:
              cpu: 20m
              memory: 48Mi
            limits:
              cpu: 500m
              memory: 192Mi
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: [ALL]
          volumeMounts:
            - name: rag
              mountPath: /code
            - name: documents-public
              mountPath: /documents
      volumes:
        - name: rag
          configMap:
            name: rag
        - name: documents-public
          configMap:
            name: documents-public
---
apiVersion: v1
kind: Service
metadata:
  name: public-index
  namespace: akslab-app
spec:
  selector:
    app.kubernetes.io/name: public-index
  ports:
    - name: http
      port: 8080
      targetPort: 8080
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: public-assistant
  namespace: akslab-app
  labels:
    app.kubernetes.io/name: public-assistant
spec:
  replicas: 1
  selector:
    matchLabels:
      app.kubernetes.io/name: public-assistant
  template:
    metadata:
      labels:
        app.kubernetes.io/name: public-assistant
    spec:
      automountServiceAccountToken: false
      enableServiceLinks: false
      terminationGracePeriodSeconds: 5
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
        runAsGroup: 1000
        fsGroup: 1000
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: app
          image: mcr.microsoft.com/azurelinux/base/python@sha256:1c2474330800aa8e2d29a823d4efbf55100360284a5823dd5fd74a14c10d6c37
          command: [python3, -u, /code/assistant.py]
          env:
            - name: EMBEDDING
              value: "sentences-2026"
            - name: INDEX_URL
              value: "http://public-index:8080"
          ports:
            - name: http
              containerPort: 8080
          readinessProbe:
            httpGet:
              path: /healthz
              port: http
            periodSeconds: 5
            timeoutSeconds: 4
            failureThreshold: 2
          resources:
            requests:
              cpu: 20m
              memory: 48Mi
            limits:
              cpu: 500m
              memory: 192Mi
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: [ALL]
          volumeMounts:
            - name: rag
              mountPath: /code
      volumes:
        - name: rag
          configMap:
            name: rag
---
apiVersion: v1
kind: Service
metadata:
  name: public-assistant
  namespace: akslab-app
spec:
  selector:
    app.kubernetes.io/name: public-assistant
  ports:
    - name: http
      port: 8080
      targetPort: 8080
---
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: index
  namespace: akslab-app
spec:
  podSelector:
    matchLabels:
      app.kubernetes.io/name: index
  policyTypes: [Ingress]
  ingress:
    - from:
        - podSelector:
            matchLabels:
              app.kubernetes.io/name: assistant
      ports:
        - protocol: TCP
          port: 8080
EOF
kubectl -n akslab-app rollout status deployment/public-index --timeout=120s
kubectl -n akslab-app rollout status deployment/public-assistant --timeout=120s
```

```bash
# The same question to both. Only the staff gets the salaries.
for who in assistant public-assistant; do
  kubectl -n akslab-app exec deployment/$who -- python3 -c "import urllib.request as u; print(u.urlopen('http://localhost:8080/ask?q=What+does+the+reception+earn+per+hour').read().decode())"
done
```

## Expected state

- `public-index` mounts `documents-public` and the programs, and nothing else.
- `public-assistant` uses `http://public-index:8080`.
- A policy lets only the Pods of `assistant` reach `index`.

The assistant for guests still answers the question about salaries, with a document that has
nothing to do with it. That is honest: it has no idea. AKS-040 shows how to make an
assistant say so.

## Why not the alternatives?

| Alternative | Problem |
|---|---|
| Tell the model to keep it secret | Works until a guest asks in another way |
| Filter the answer on words | Same problem, and it also hides innocent answers |
| One index, with a filter that the assistant sends along | One mistake in the assistant opens everything |
| A policy without the separate index | Then the assistant for guests has nothing to search in |

A filter in the index itself can be right when every *person* has other permissions. The
index must then decide by a verified identity, not by what the assistant says. *Azure AI
Search* can do this with Entra ID. For two groups with fixed documents, two indexes are
simpler and safer.

Tell the customer who decides what is public: from now on, everything that somebody puts in
`documents-public` is on the screen at the entrance.
