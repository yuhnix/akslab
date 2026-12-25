package kubernetes

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

func bufioReader(b []byte) *bufio.Reader { return bufio.NewReader(bytes.NewReader(b)) }

const probeLabel = "akslab.io/pull-probe"

// ProbeResult is what a fresh pull showed.
type ProbeResult struct {
	Running     bool
	Pull        PullStatus
	Message     string
	ImageID     string
	PullSecrets []string // credentials injected by the namespace or service account
}

// PullProbe starts a temporary Pod that must pull the image again, waits for a
// result and always removes the Pod. A deadline is returned as an error, never as
// a pass.
func PullProbe(ctx context.Context, c kubernetes.Interface, namespace, serviceAccount, image string, timeout time.Duration) (res ProbeResult, err error) {
	pods := c.CoreV1().Pods(namespace)
	if err := pods.DeleteCollection(ctx, metav1.DeleteOptions{}, metav1.ListOptions{LabelSelector: probeLabel + "=true"}); err != nil {
		return res, fmt.Errorf("remove earlier probes: %w", err)
	}
	pod, err := pods.Create(ctx, probePod(namespace, serviceAccount, image, timeout), metav1.CreateOptions{})
	if err != nil {
		return res, fmt.Errorf("start pull probe: %w", err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		zero := int64(0)
		if derr := pods.Delete(cleanup, pod.Name, metav1.DeleteOptions{GracePeriodSeconds: &zero}); derr != nil && !apierrors.IsNotFound(derr) {
			err = errors.Join(err, fmt.Errorf("remove pull probe %s: %w", pod.Name, derr))
		}
	}()
	for _, s := range pod.Spec.ImagePullSecrets {
		res.PullSecrets = append(res.PullSecrets, s.Name)
	}

	wait, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		cur, err := pods.Get(wait, pod.Name, metav1.GetOptions{})
		if err != nil {
			return res, err
		}
		for _, s := range cur.Status.ContainerStatuses {
			res.ImageID = s.ImageID
			if s.State.Running != nil {
				res.Running = true
				return res, nil
			}
			if s.State.Terminated != nil {
				res.Message = "the probe container exited: " + s.State.Terminated.Reason
				return res, nil
			}
		}
		status, message, err := podPullError(wait, c, cur)
		if err != nil {
			return res, err
		}
		if status != PullUnknown {
			res.Pull, res.Message = status, message
			return res, nil
		}
		if err := sleep(wait); err != nil {
			return res, fmt.Errorf("pull probe did not finish within %s: %w", timeout, err)
		}
	}
}

func probePod(namespace, serviceAccount, image string, timeout time.Duration) *corev1.Pod {
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	yes, no := true, false
	deadline := int64(timeout.Seconds()) + 60
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "akslab-pull-probe-" + hex.EncodeToString(suffix), Namespace: namespace,
			Labels: map[string]string{probeLabel: "true"},
		},
		Spec: corev1.PodSpec{
			ServiceAccountName: serviceAccount, AutomountServiceAccountToken: &no, EnableServiceLinks: &no,
			RestartPolicy: corev1.RestartPolicyNever, ActiveDeadlineSeconds: &deadline,
			SecurityContext: &corev1.PodSecurityContext{RunAsNonRoot: &yes, SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}},
			Containers: []corev1.Container{{
				Name: "probe", Image: image, ImagePullPolicy: corev1.PullAlways,
				Resources: corev1.ResourceRequirements{
					Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("50m"), corev1.ResourceMemory: resource.MustParse("96Mi")},
					Limits:   corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("500m"), corev1.ResourceMemory: resource.MustParse("256Mi")},
				},
				SecurityContext: &corev1.SecurityContext{AllowPrivilegeEscalation: &no, Capabilities: &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}}},
			}},
		},
	}
}

// DeploymentState is the observed state of the learner's workload.
type DeploymentState struct {
	Images             []string
	Replicas           int32
	Ready              int32
	Updated            int32
	Current            bool // the controller has seen the latest spec
	ServiceAccount     string
	PullSecrets        []string // on the Pod template or its service account
	RegistrySecrets    []string // docker credentials stored in the namespace
	TemplatePullPolicy corev1.PullPolicy
}

// InspectDeployment reads the workload and everything that could feed it registry
// credentials.
func InspectDeployment(ctx context.Context, c kubernetes.Interface, namespace, name string) (*DeploymentState, error) {
	d, err := c.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	st := &DeploymentState{
		Ready: d.Status.ReadyReplicas, Updated: d.Status.UpdatedReplicas, Replicas: 1,
		Current: d.Status.ObservedGeneration >= d.Generation, ServiceAccount: d.Spec.Template.Spec.ServiceAccountName,
	}
	if d.Spec.Replicas != nil {
		st.Replicas = *d.Spec.Replicas
	}
	for _, ct := range append(append([]corev1.Container{}, d.Spec.Template.Spec.InitContainers...), d.Spec.Template.Spec.Containers...) {
		st.Images = append(st.Images, ct.Image)
	}
	for _, s := range d.Spec.Template.Spec.ImagePullSecrets {
		st.PullSecrets = append(st.PullSecrets, "deployment/"+s.Name)
	}
	account := st.ServiceAccount
	if account == "" {
		account = "default"
	}
	sa, err := c.CoreV1().ServiceAccounts(namespace).Get(ctx, account, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	for _, s := range sa.ImagePullSecrets {
		st.PullSecrets = append(st.PullSecrets, "serviceaccount/"+s.Name)
	}
	secrets, err := c.CoreV1().Secrets(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	for _, s := range secrets.Items {
		if s.Type == corev1.SecretTypeDockerConfigJson || s.Type == corev1.SecretTypeDockercfg {
			st.RegistrySecrets = append(st.RegistrySecrets, s.Name) // names only, never values
		}
	}
	return st, nil
}

// MatchesDigest reports whether a runtime image ID refers to a digest.
func MatchesDigest(imageID, digest string) bool { return strings.HasSuffix(imageID, digest) }
