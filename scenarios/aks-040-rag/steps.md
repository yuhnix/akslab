# Steps

## Order two models

A language model knows a lot about the world and nothing about this camping site. If you ask
anyway, it makes up something that sounds right. **RAG**, *retrieval-augmented generation*,
solves that: first look up the text that belongs to the question, then let the model answer
from that text only.

You need two models. The first one writes. The second one is an **embedding model**: it
turns a text into a list of 1536 numbers that stands for its meaning. "Dog" and "pet" get
almost the same numbers. That is how you find the right document when a guest uses other
words.

`GlobalStandard` means that Azure may process a request in any region; `DataZoneStandard`
keeps it within the EU, if your subscription has quota for it. The capacity is a limit per
minute, not something you pay for in advance. Then you switch off the API keys, so that only
accounts with a role can use the models.

**Done when** both models are ready and accept no keys.

### Commands

```bash
MODEL=gpt-5.4-mini
az cognitiveservices account create -g "$RESOURCE_GROUP" -n "oai-${CLUSTER: -10}" -l "$LOCATION" \
  --kind OpenAI --sku S0 --custom-domain "oai-${CLUSTER: -10}" --yes
az cognitiveservices account deployment create -g "$RESOURCE_GROUP" -n "oai-${CLUSTER: -10}" \
  --deployment-name "$MODEL" --model-format OpenAI --model-name "$MODEL" --model-version 2026-03-17 \
  --sku-name GlobalStandard --sku-capacity 30
az cognitiveservices account deployment create -g "$RESOURCE_GROUP" -n "oai-${CLUSTER: -10}" \
  --deployment-name text-embedding-3-small --model-format OpenAI --model-name text-embedding-3-small --model-version 1 \
  --sku-name GlobalStandard --sku-capacity 30
```

```bash
az resource update --set properties.disableLocalAuth=true -o none \
  --ids "$(az cognitiveservices account show -g "$RESOURCE_GROUP" -n "oai-${CLUSTER: -10}" --query id -o tsv)"
```

## Give the assistant an identity

The programs have to show who they are. You make a **managed identity**, an account without
a password, and connect it to one service account in the cluster with a **federated
credential**. AKS gives the Pods a proof of that service account, and Entra ID exchanges it
for access. This is called *workload identity*.

The role *Cognitive Services OpenAI User* allows using the models, and not managing them.
You give it on this one resource.

**Done when** only the service account `assistant` can use the models.

### Commands

```bash
az identity create -g "$RESOURCE_GROUP" -n id-assistant -o none
az identity federated-credential create -g "$RESOURCE_GROUP" --identity-name id-assistant -n assistant \
  --issuer "$(az aks show -g "$RESOURCE_GROUP" -n "$CLUSTER" --query oidcIssuerProfile.issuerUrl -o tsv)" \
  --subject system:serviceaccount:akslab-app:assistant --audiences api://AzureADTokenExchange
```

```bash
az role assignment create --role "Cognitive Services OpenAI User" \
  --scope "$(az cognitiveservices account show -g "$RESOURCE_GROUP" -n "oai-${CLUSTER: -10}" --query id -o tsv)" \
  --assignee-object-id "$(az identity show -g "$RESOURCE_GROUP" -n id-assistant --query principalId -o tsv)" \
  --assignee-principal-type ServicePrincipal
```

```bash
kubectl -n akslab-app create serviceaccount assistant
kubectl -n akslab-app annotate serviceaccount assistant \
  azure.workload.identity/client-id="$(az identity show -g "$RESOURCE_GROUP" -n id-assistant --query clientId -o tsv)"
```

## Turn the documents into an index

You do the work in advance: cut every document into pieces, ask the embedding model for the
numbers of each piece, and store text and numbers together. That is the **index**.

The size of the pieces matters. A whole document mixes subjects, so its numbers stand for
nothing in particular. A single sentence often makes no sense on its own. Here a piece is a
paragraph, with the title of its document in front.

The program also stores a fingerprint of every piece. When a document changes, only the
changed piece goes to the model again. And it stores the *name* of the embedding model:
numbers of two different models cannot be compared, although nothing would report an error.

A role can take five minutes to arrive, so an error with 401 or 403 may solve itself: delete
the Job and try again.

**Done when** the Job `index` has stored the documents.

### Commands

```bash
kubectl -n akslab-app get configmap documents -o yaml | less
```

```bash
ENDPOINT=$(az cognitiveservices account show -g "$RESOURCE_GROUP" -n "oai-${CLUSTER: -10}" --query properties.endpoint -o tsv)
kubectl apply -f - <<EOF
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: index
  namespace: akslab-app
spec:
  accessModes: [ReadWriteOnce]
  storageClassName: managed-csi
  resources:
    requests:
      storage: 1Gi
---
apiVersion: batch/v1
kind: Job
metadata:
  name: index
  namespace: akslab-app
spec:
  backoffLimit: 1
  template:
    metadata:
      labels:
        azure.workload.identity/use: "true"
    spec:
      serviceAccountName: assistant
      automountServiceAccountToken: false
      restartPolicy: Never
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
        runAsGroup: 1000
        fsGroup: 1000
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: index
          image: mcr.microsoft.com/azurelinux/base/python@sha256:1c2474330800aa8e2d29a823d4efbf55100360284a5823dd5fd74a14c10d6c37
          command: [python3, -u, /code/index.py]
          env:
            - name: MODEL_ENDPOINT
              value: "$ENDPOINT"
            - name: EMBEDDING
              value: "text-embedding-3-small"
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
            - name: documents
              mountPath: /documents
            - name: index
              mountPath: /index
      volumes:
        - name: rag
          configMap:
            name: rag
        - name: documents
          configMap:
            name: documents
        - name: index
          persistentVolumeClaim:
            claimName: index
EOF
```

```bash
kubectl -n akslab-app wait --for=condition=complete job/index --timeout=180s
kubectl -n akslab-app logs job/index
```

## Put the assistant to work

For every question the assistant takes four small steps: ask the numbers of the question,
find the three closest pieces, send question and pieces to the language model, and check the
answer. Read `assistant.py`; the function `ask` is all there is to it.

Three things keep it honest. The model gets the instruction to use only the sources, and to
say `UNKNOWN` otherwise. It has to name its source. And the program accepts only names of
documents that it really sent along. Without a valid source, the guest hears "I do not
know". An instruction is a request; the check in the program is a rule.

**Done when** the assistant runs.

### Commands

```bash
kubectl -n akslab-app get configmap rag -o jsonpath='{.data.assistant\.py}' | less
```

```bash
MODEL=gpt-5.4-mini
ENDPOINT=$(az cognitiveservices account show -g "$RESOURCE_GROUP" -n "oai-${CLUSTER: -10}" --query properties.endpoint -o tsv)
kubectl apply -f - <<EOF
apiVersion: apps/v1
kind: Deployment
metadata:
  name: assistant
  namespace: akslab-app
  labels:
    app.kubernetes.io/name: assistant
spec:
  replicas: 1
  selector:
    matchLabels:
      app.kubernetes.io/name: assistant
  template:
    metadata:
      labels:
        app.kubernetes.io/name: assistant
        azure.workload.identity/use: "true"
    spec:
      serviceAccountName: assistant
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
            - name: MODEL_ENDPOINT
              value: "$ENDPOINT"
            - name: EMBEDDING
              value: "text-embedding-3-small"
            - name: MODEL
              value: "$MODEL"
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
            - name: index
              mountPath: /index
      volumes:
        - name: rag
          configMap:
            name: rag
        - name: index
          persistentVolumeClaim:
            claimName: index
---
apiVersion: v1
kind: Service
metadata:
  name: assistant
  namespace: akslab-app
spec:
  selector:
    app.kubernetes.io/name: assistant
  ports:
    - name: http
      port: 8080
      targetPort: 8080
EOF
```

```bash
kubectl -n akslab-app rollout status deployment assistant --timeout=120s
```

```bash
# Ask it something yourself, at http://localhost:8080/ask?q=May+my+dog+come+along
kubectl -n akslab-app port-forward service/assistant 8080:8080
```

## Give it an exam

One good answer proves nothing. You need questions of which a person knows the right answer,
and a program that counts. Then you can change a model, an instruction or the size of the
pieces, and see whether it got better or worse.

The exam asks for the *source*, not for the exact words, because a language model says the
same thing in many ways. The last question is the most important one. The swimming pool does
not exist, and the only right answer is that the assistant does not know.

**Done when** all four answers are right.

### Commands

```bash
kubectl apply -f - <<'EOF'
apiVersion: batch/v1
kind: Job
metadata:
  name: exam
  namespace: akslab-app
spec:
  backoffLimit: 1
  template:
    spec:
      automountServiceAccountToken: false
      restartPolicy: Never
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
        runAsGroup: 1000
        fsGroup: 1000
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: exam
          image: mcr.microsoft.com/azurelinux/base/python@sha256:1c2474330800aa8e2d29a823d4efbf55100360284a5823dd5fd74a14c10d6c37
          command: [python3, -u, /code/exam.py]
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
EOF
```

```bash
kubectl -n akslab-app wait --for=condition=complete job/exam --timeout=300s
kubectl -n akslab-app logs job/exam
```
