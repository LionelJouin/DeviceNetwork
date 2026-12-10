/*
Copyright 2026 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package framework

import (
	"bytes"
	"context"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"
	gomegatypes "github.com/onsi/gomega/types"
	v1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/remotecommand"
)

// podStartTimeout covers the pull of the image on a fresh node.
const podStartTimeout = 2 * time.Minute

// Interface is a network interface as seen from inside a pod.
type Interface struct {
	Name string
	// Up is the administrative state of the interface.
	Up  bool
	MAC string
	// Addresses are the IPv4 and IPv6 addresses, in CIDR notation.
	Addresses []string
}

// CreatePod creates the claim templates and the pod in the namespace of the
// spec, with one claim of the pod per template, and returns the pod without
// waiting for it to start. A template that already exists is shared with the
// pods created before. A pod without a name is named "pod", followed from the
// second one of the spec by its number.
func (f *Framework) CreatePod(ctx context.Context, pod *v1.Pod, claims ...*resourcev1.ResourceClaimTemplate) *v1.Pod {
	if pod.Name == "" {
		f.pods++
		pod.Name = numbered("pod", f.pods)
	}

	ginkgo.By(fmt.Sprintf("creating Pod %s with %d claim(s)", pod.Name, len(claims)))

	for _, claim := range claims {
		_, err := f.KubeClient.ResourceV1().ResourceClaimTemplates(f.Namespace).Create(ctx, claim, metav1.CreateOptions{})
		if !apierrors.IsAlreadyExists(err) {
			gomega.Expect(err).NotTo(gomega.HaveOccurred())
		}

		pod.Spec.ResourceClaims = append(pod.Spec.ResourceClaims, v1.PodResourceClaim{
			Name:                      claim.Name,
			ResourceClaimTemplateName: &claim.Name,
		})
	}

	created, err := f.KubeClient.CoreV1().Pods(f.Namespace).Create(ctx, pod, metav1.CreateOptions{})
	gomega.Expect(err).NotTo(gomega.HaveOccurred())

	return created
}

// WaitRunning waits for the pod to be running and returns it.
func (f *Framework) WaitRunning(ctx context.Context, pod *v1.Pod) *v1.Pod {
	ginkgo.By(fmt.Sprintf("waiting for Pod %s to be running", pod.Name))

	gomega.Eventually(f.PodPhase).WithContext(ctx).WithArguments(pod).WithTimeout(podStartTimeout).
		Should(gomega.Equal(v1.PodRunning), "pod %s is not running", pod.Name)

	running, err := f.KubeClient.CoreV1().Pods(pod.Namespace).Get(ctx, pod.Name, metav1.GetOptions{})
	gomega.Expect(err).NotTo(gomega.HaveOccurred())

	return running
}

// RunPod creates the pod as CreatePod does, waits for it to be running and
// returns it.
func (f *Framework) RunPod(ctx context.Context, pod *v1.Pod, claims ...*resourcev1.ResourceClaimTemplate) *v1.Pod {
	return f.WaitRunning(ctx, f.CreatePod(ctx, pod, claims...))
}

// PodPhase returns the phase of the pod.
func (f *Framework) PodPhase(ctx context.Context, pod *v1.Pod) (v1.PodPhase, error) {
	current, err := f.KubeClient.CoreV1().Pods(pod.Namespace).Get(ctx, pod.Name, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("failed to get pod %s: %w", pod.Name, err)
	}

	return current.Status.Phase, nil
}

// DeletePod deletes the pod and waits until it is gone.
func (f *Framework) DeletePod(ctx context.Context, pod *v1.Pod) {
	ginkgo.By(fmt.Sprintf("deleting Pod %s", pod.Name))

	err := f.KubeClient.CoreV1().Pods(pod.Namespace).Delete(ctx, pod.Name, metav1.DeleteOptions{})
	gomega.Expect(err).NotTo(gomega.HaveOccurred())

	gomega.Eventually(ctx, func(g gomega.Gomega) {
		_, err := f.KubeClient.CoreV1().Pods(pod.Namespace).Get(ctx, pod.Name, metav1.GetOptions{})
		g.Expect(apierrors.IsNotFound(err)).To(gomega.BeTrue(), "pod %s still exists", pod.Name)
	}).Should(gomega.Succeed())
}

// RecreateSandbox stops the sandbox of the pod and waits for the kubelet to
// have started the pod again in a new one. The pod keeps its name and its
// claims, and gets a new network namespace.
func (f *Framework) RecreateSandbox(ctx context.Context, pod *v1.Pod) {
	ginkgo.By(fmt.Sprintf("recreating the sandbox of Pod %s", pod.Name))

	restarts, err := f.restarts(ctx, pod)
	gomega.Expect(err).NotTo(gomega.HaveOccurred())

	// The processes of the pod share one namespace (see Pod): the first one
	// is the process of the sandbox, which ends with it.
	_, err = f.Exec(ctx, pod, "kill", "1")
	gomega.Expect(err).NotTo(gomega.HaveOccurred())

	gomega.Eventually(f.restarts).WithContext(ctx).WithArguments(pod).WithTimeout(podStartTimeout).
		Should(gomega.Equal(restarts+1), "pod %s was not started again", pod.Name)
}

// restarts returns how many times the container of the pod was started again.
// It fails while the container is not running.
func (f *Framework) restarts(ctx context.Context, pod *v1.Pod) (int32, error) {
	current, err := f.KubeClient.CoreV1().Pods(pod.Namespace).Get(ctx, pod.Name, metav1.GetOptions{})
	if err != nil {
		return 0, fmt.Errorf("failed to get pod %s: %w", pod.Name, err)
	}

	if len(current.Status.ContainerStatuses) != 1 || current.Status.ContainerStatuses[0].State.Running == nil {
		return 0, fmt.Errorf("the container of pod %s is not running", pod.Name)
	}

	return current.Status.ContainerStatuses[0].RestartCount, nil
}

// Exec runs the command in the container of the pod and returns its standard
// output.
func (f *Framework) Exec(ctx context.Context, pod *v1.Pod, command ...string) (string, error) {
	request := f.KubeClient.CoreV1().RESTClient().Post().
		Resource("pods").
		Name(pod.Name).
		Namespace(pod.Namespace).
		SubResource("exec").
		VersionedParams(&v1.PodExecOptions{
			Container: ContainerName,
			Command:   command,
			Stdout:    true,
			Stderr:    true,
		}, scheme.ParameterCodec)

	executor, err := remotecommand.NewSPDYExecutor(f.restConfig, "POST", request.URL())
	if err != nil {
		return "", fmt.Errorf("failed to create the executor: %w", err)
	}

	var stdout, stderr bytes.Buffer

	err = executor.StreamWithContext(ctx, remotecommand.StreamOptions{Stdout: &stdout, Stderr: &stderr})
	if err != nil {
		return "", fmt.Errorf("failed to run %q in pod %s (stderr: %q): %w", command, pod.Name, stderr.String(), err)
	}

	return stdout.String(), nil
}

// Interfaces returns the network interfaces of the pod, by name.
func (f *Framework) Interfaces(ctx context.Context, pod *v1.Pod) (map[string]Interface, error) {
	links, err := f.Exec(ctx, pod, "ip", "-o", "link")
	if err != nil {
		return nil, err
	}

	addresses, err := f.Exec(ctx, pod, "ip", "-o", "addr")
	if err != nil {
		return nil, err
	}

	return parseInterfaces(links, addresses), nil
}

// parseInterfaces reads the output of "ip -o link" and "ip -o addr":
//
//	2: eth0@if7: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500 qdisc noqueue state UP qlen 1000\    link/ether 5e:10:6b:f4:3a:9c brd ff:ff:ff:ff:ff:ff
//	2: eth0    inet 10.42.0.9/24 brd 10.42.0.255 scope global eth0\       valid_lft forever preferred_lft forever
func parseInterfaces(links, addresses string) map[string]Interface {
	interfaces := map[string]Interface{}

	for line := range strings.Lines(links) {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}

		// A name is followed by "@" and its peer for some link types.
		name, _, _ := strings.Cut(strings.TrimSuffix(fields[1], ":"), "@")
		iface := Interface{Name: name}

		for _, flag := range strings.Split(strings.Trim(fields[2], "<>"), ",") {
			if flag == "UP" {
				iface.Up = true
			}
		}

		for i, field := range fields[:len(fields)-1] {
			if field == "link/ether" {
				iface.MAC = fields[i+1]
			}
		}

		interfaces[name] = iface
	}

	for line := range strings.Lines(addresses) {
		fields := strings.Fields(line)
		if len(fields) < 4 || (fields[2] != "inet" && fields[2] != "inet6") {
			continue
		}

		iface, ok := interfaces[fields[1]]
		if !ok {
			continue
		}

		iface.Addresses = append(iface.Addresses, fields[3])
		interfaces[fields[1]] = iface
	}

	return interfaces
}

// RDMADevices returns the RDMA devices the pod sees bound to the interface.
//
// An RDMA device is bound to an interface when one of its port GID backlinks
// (gid_attrs/ndevs/*) names it.
func (f *Framework) RDMADevices(ctx context.Context, pod *v1.Pod, interfaceName string) ([]string, error) {
	stdout, err := f.Exec(ctx, pod, "sh", "-c",
		`grep -l -x -F "$0" /sys/class/infiniband/*/ports/*/gid_attrs/ndevs/* 2>/dev/null | cut -d/ -f5 | sort -u`,
		interfaceName)
	if err != nil {
		return nil, err
	}

	return strings.Fields(stdout), nil
}

// BeInCIDR matches an address, with or without its prefix length, that
// belongs to the range.
func BeInCIDR(cidr string) gomegatypes.GomegaMatcher {
	return gomega.WithTransform(func(address string) (bool, error) {
		prefix, err := netip.ParsePrefix(cidr)
		if err != nil {
			return false, fmt.Errorf("failed to parse range %q: %w", cidr, err)
		}

		ip, _, _ := strings.Cut(address, "/")

		parsed, err := netip.ParseAddr(ip)
		if err != nil {
			return false, fmt.Errorf("failed to parse address %q: %w", address, err)
		}

		return prefix.Contains(parsed), nil
	}, gomega.BeTrue())
}

// HaveInterface matches the interfaces of a pod that have the interface of
// the network data: up, with its hardware address and its addresses.
func HaveInterface(networkData *resourcev1.NetworkDeviceData) gomegatypes.GomegaMatcher {
	matchers := make([]gomegatypes.GomegaMatcher, 0, 2+len(networkData.IPs))
	matchers = append(matchers,
		gomega.HaveField("Up", gomega.BeTrue()),
		gomega.HaveField("MAC", gomega.Equal(networkData.HardwareAddress)),
	)

	for _, ip := range networkData.IPs {
		matchers = append(matchers, gomega.HaveField("Addresses", gomega.ContainElement(ip)))
	}

	return gomega.HaveKeyWithValue(networkData.InterfaceName, gomega.SatisfyAll(matchers...))
}

// Ping sends one echo request from the pod to the address, which can be in
// CIDR notation, and returns an error if no reply comes back.
func (f *Framework) Ping(ctx context.Context, pod *v1.Pod, address string) error {
	ip, _, _ := strings.Cut(address, "/")

	_, err := f.Exec(ctx, pod, "ping", "-c", "1", "-W", "1", ip)

	return err
}
