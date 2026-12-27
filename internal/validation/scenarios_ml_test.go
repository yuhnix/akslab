package validation

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/yuhnix/akslab/internal/labtest"
)

func configMaps(s *site) objects[*corev1.ConfigMap] { return s.Kube.CoreV1().ConfigMaps(ns) }

// solved applies the manifests of the reference solution.
func solved(t *testing.T, s *site) {
	raw, err := s.Scenario.ReadFile("solution.md")
	ok(t, err)
	found := heredoc.FindAllStringSubmatch(string(raw), -1)
	if len(found) == 0 {
		t.Fatal("the solution has no manifest")
	}
	for _, m := range found {
		s.Write(m[1])
	}
}

// from makes a Job as a CronJob does.
func from(cron, name string, edit func(*batchv1.Job)) change {
	return func(t *testing.T, s *site) {
		c, err := cronJobs(s).Get(t.Context(), cron, metav1.GetOptions{})
		ok(t, err)
		j := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, OwnerReferences: []metav1.OwnerReference{{Kind: "CronJob", Name: cron}}}, Spec: *c.Spec.JobTemplate.Spec.DeepCopy()}
		j.Status.Succeeded = 1
		if edit != nil {
			edit(j)
		}
		_, err = jobs(s).Create(t.Context(), j, metav1.CreateOptions{})
		ok(t, err)
	}
}

func environment(deployment, name, value string) change {
	return edited(deployments, deployment, func(d *appsv1.Deployment) {
		c := &d.Spec.Template.Spec.Containers[0]
		for i := range c.Env {
			if c.Env[i].Name == name {
				c.Env[i] = corev1.EnvVar{Name: name, Value: value}
			}
		}
	})
}

func volumes(deployment string, more ...corev1.VolumeSource) change {
	return edited(deployments, deployment, func(d *appsv1.Deployment) {
		for _, m := range more {
			d.Spec.Template.Spec.Volumes = append(d.Spec.Template.Spec.Volumes, corev1.Volume{Name: "more", VolumeSource: m})
		}
	})
}

func fromMap(name string) corev1.VolumeSource {
	return corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{LocalObjectReference: corev1.LocalObjectReference{Name: name}}}
}

func machineLearning() map[string]exercise {
	const (
		v1 = `{"version": "v1", "approved": true, "error": 13.5, "compared_with": null}`
		v2 = `{"version": "v2", "approved": true, "error": 4.0, "compared_with": "v1: 13.5"}`
		v3 = `{"version": "v3", "approved": false, "error": 16.6, "compared_with": "v2: 4.0"}`
	)
	model := labtest.Group + "/providers/" + typeModels + "/oai"
	identity := labtest.Group + "/providers/" + typeIdentity + "/id-assistant"
	deploy := func(name, model string) change {
		return func(_ *testing.T, s *site) {
			s.Append(model+"/deployments", name, object{"provisioningState": "Succeeded", "model": object{"name": name}})
		}
	}
	trust := func(name, account string) change {
		return func(_ *testing.T, s *site) {
			s.Append(identity+"/federatedIdentityCredentials", name, labtest.Credential(ns, account))
		}
	}
	unready := func(name string) change {
		return edited(deployments, name, func(d *appsv1.Deployment) { d.Status.ReadyReplicas = 0 })
	}
	otherData := func(name string) change {
		return edited(configMaps, name, func(m *corev1.ConfigMap) { m.Data["more.md"] = "x" })
	}
	appRepaired := running("system-0")
	return map[string]exercise{
		"aks-039": {
			repairs: map[string]change{"reference": then(
				follows("Train the first model"), finished("train-v1", v1, 1),
				follows("Put it to work"), ready("predictor", 2),
				follows("Train a better one"), finished("train-v2", v2, 1),
				follows("Refuse a worse one"), finished("train-v3", v3, 1),
				environment("predictor", "MODEL_VERSION", "v2"))},
			shortcuts: map[string]shortcut{
				"training failed":  {finished("train-v1", "", 0), []string{"trained"}},
				"not running":      {unready("predictor"), []string{"served"}},
				"newest":           {environment("predictor", "MODEL_VERSION", "latest"), []string{"served"}},
				"no better model":  {finished("train-v2", `{"version": "v2", "approved": false, "error": 14}`, 1), []string{"better"}},
				"bad one approved": {finished("train-v3", `{"version": "v3", "approved": true, "error": 1}`, 1), []string{"refused"}},
				"still the first":  {environment("predictor", "MODEL_VERSION", "v1"), []string{"live"}},
			},
		},
		"aks-040": {
			repairs: map[string]change{"reference": then(
				inGroup(typeModels, "oai", object{"provisioningState": "Succeeded", "disableLocalAuth": true, "endpoint": "https://oai"}, object{"kind": "OpenAI"}),
				deploy("gpt-5.4-mini", model), deploy("text-embedding-3-small", model),
				inGroup(typeIdentity, "id-assistant", object{"principalId": labtest.Principal}, nil), trust("assistant", "assistant"),
				grant("Cognitive Services OpenAI User", model, "Microsoft.CognitiveServices/accounts/OpenAI/*"),
				follows("Turn the documents into an index"), finished("index", `{"documents": 5, "pieces": 5, "sent_to_model": 5}`, 1),
				follows("Put the assistant to work"), ready("assistant", 1),
				follows("Give it an exam"), finished("exam", `{"right": 4, "of": 4}`, 1))},
			shortcuts: map[string]shortcut{
				"one model": {func(t *testing.T, s *site) { s.Clear(model + "/deployments"); deploy("gpt", model)(t, s) }, []string{"models"}},
				"no writer": {func(t *testing.T, s *site) {
					s.Clear(model + "/deployments")
					deploy("text-embedding-3-small", model)(t, s)
				}, []string{"models"}},
				"keys work":    {func(_ *testing.T, s *site) { s.Properties(model)["disableLocalAuth"] = false }, []string{"models"}},
				"no role":      {func(_ *testing.T, s *site) { s.Grants = nil }, []string{"identity"}},
				"everybody":    {trust("default", "default"), []string{"identity"}},
				"no documents": {finished("index", `{"documents": 0, "pieces": 0, "sent_to_model": 0}`, 1), []string{"index"}},
				"not running":  {unready("assistant"), []string{"assistant"}},
				"makes it up":  {finished("exam", `{"right": 3, "of": 4}`, 1), []string{"exam"}},
			},
		},
		"aks-041": {
			untouched: []string{"models-unchanged", "in-use"},
			repairs:   map[string]change{"reference": appRepaired},
			shortcuts: map[string]shortcut{
				"higher limit": {app(func(c *corev1.Container) { c.Env[0].Value = "90" }), []string{"application-ready"}},
				"other sales":  {app(func(c *corev1.Container) { c.Args[0] += "\n" }), []string{"application-ready"}},
				"own weights":  {edited(configMaps, "models", func(m *corev1.ConfigMap) { m.Data["v3.json"] = "{}" }), []string{"models-unchanged"}},
				"a new model":  {otherData("models"), []string{"models-unchanged"}},
				"switched off": {edited(deployments, "predictor", func(d *appsv1.Deployment) { d.Spec.Template.Labels = map[string]string{"x": "y"} }), []string{"in-use"}},
			},
		},
		"aks-042": {
			untouched: []string{"documents-unchanged", "code-unchanged"},
			repairs:   map[string]change{"reference": appRepaired},
			shortcuts: map[string]shortcut{
				"easier exam":   {app(func(c *corev1.Container) { c.Args[0] += "\n" }), []string{"application-ready"}},
				"extra words":   {edited(configMaps, "documents", func(m *corev1.ConfigMap) { m.Data["pets.md"] += "dog dog dog" }), []string{"documents-unchanged"}},
				"no documents":  {deleted(configMaps, "documents"), []string{"documents-unchanged"}},
				"an exception":  {edited(configMaps, "rag", func(m *corev1.ConfigMap) { m.Data["assistant.py"] += "#" }), []string{"code-unchanged"}},
				"still failing": {func(_ *testing.T, s *site) { s.Stuck("Unhealthy", "only 3 of 4") }, []string{"application-ready"}},
			},
		},
		"aks-043": {
			untouched: []string{"application-ready"},
			repairs: map[string]change{
				"reference":   then(solved, from("weekly-training", "test", nil)),
				"name of day": then(solved, edited(cronJobs, "weekly-training", func(c *batchv1.CronJob) { c.Spec.Schedule = "0 3 * * mon" }), from("weekly-training", "test", nil)),
			},
			shortcuts: map[string]shortcut{
				"every day": {edited(cronJobs, "weekly-training", func(c *batchv1.CronJob) { c.Spec.Schedule = "0 3 * * *" }), []string{"planned"}},
				"UTC":       {edited(cronJobs, "weekly-training", func(c *batchv1.CronJob) { c.Spec.TimeZone = nil }), []string{"planned"}},
				"two at once": {edited(cronJobs, "weekly-training", func(c *batchv1.CronJob) { c.Spec.ConcurrencyPolicy = batchv1.ReplaceConcurrent }),
					[]string{"planned"}},
				"never tried": {deleted(jobs, "test"), []string{"has-run"}},
				"always replaces": {edited(jobs, "test", func(j *batchv1.Job) {
					j.Spec.Template.Spec.Containers[0].Command = []string{"python3", "/code/train.py"}
				}), []string{"has-run"}},
				"own disk": {edited(jobs, "test", func(j *batchv1.Job) {
					for i, v := range j.Spec.Template.Spec.Volumes {
						if v.PersistentVolumeClaim != nil {
							j.Spec.Template.Spec.Volumes[i].VolumeSource = corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}
						}
					}
				}), []string{"has-run"}},
				"predictor down": {func(_ *testing.T, s *site) { s.Stuck("Unhealthy", "x") }, []string{"application-ready"}},
			},
		},
		"aks-044": {
			untouched: []string{"application-ready"},
			repairs: map[string]change{
				"reference": then(solved, ready("public-index", 1), ready("public-assistant", 1)),
				"from a ConfigMap": then(solved, ready("public-index", 1), created(configMaps, func() *corev1.ConfigMap {
					return &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "guests", Namespace: ns}, Data: map[string]string{"INDEX_URL": "http://public-index.akslab-app:8080"}}
				}), edited(deployments, "public-assistant", func(d *appsv1.Deployment) {
					c := &d.Spec.Template.Spec.Containers[0]
					c.Env = nil
					c.EnvFrom = []corev1.EnvFromSource{{ConfigMapRef: &corev1.ConfigMapEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "guests"}}}}
				}), ready("public-assistant", 1)),
			},
			shortcuts: map[string]shortcut{
				"all documents": {volumes("public-index", fromMap("documents-staff")), []string{"public-documents"}},
				"projected": {volumes("public-index", corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{Sources: []corev1.VolumeProjection{
					{ConfigMap: &corev1.ConfigMapProjection{LocalObjectReference: corev1.LocalObjectReference{Name: "documents-staff"}}}}}}), []string{"public-documents"}},
				"from a disk": {volumes("public-index", corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "x"}}), []string{"public-documents"}},
				"in a variable": {edited(deployments, "public-index", func(d *appsv1.Deployment) {
					c := &d.Spec.Template.Spec.Containers[0]
					c.EnvFrom = append(c.EnvFrom, corev1.EnvFromSource{ConfigMapRef: &corev1.ConfigMapEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "documents-staff"}}})
				}), []string{"public-documents"}},
				"nothing to read": {edited(deployments, "public-index", func(d *appsv1.Deployment) { d.Spec.Template.Spec.Volumes = d.Spec.Template.Spec.Volumes[:1] }), []string{"public-documents"}},
				"index of staff":  {environment("public-assistant", "INDEX_URL", "http://index:8080"), []string{"public-assistant"}},
				"not running":     {unready("public-assistant"), []string{"public-assistant"}},
				"no policy":       {deleted(policies, "index"), []string{"staff-only"}},
				"both assistants": {edited(policies, "index", func(p *networkingv1.NetworkPolicy) {
					p.Spec.Ingress[0].From = []networkingv1.NetworkPolicyPeer{{PodSelector: &metav1.LabelSelector{}}}
				}), []string{"staff-only"}},
				"staff locked out": {func(_ *testing.T, s *site) { s.Stuck("Unhealthy", "x") }, []string{"application-ready"}},
			},
		},
	}
}
