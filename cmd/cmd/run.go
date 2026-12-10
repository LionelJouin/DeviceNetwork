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

package cmd

import (
	"context"
	"flag"
	"fmt"
	"time"

	"github.com/lioneljouin/devicenetwork/apis/v1alpha1"
	devicenetworkclientset "github.com/lioneljouin/devicenetwork/pkg/client/clientset/versioned"
	devicenetworkinformers "github.com/lioneljouin/devicenetwork/pkg/client/informers/externalversions"
	"github.com/lioneljouin/devicenetwork/pkg/configurators"
	"github.com/lioneljouin/devicenetwork/pkg/controllers/devicenetwork"
	"github.com/lioneljouin/devicenetwork/pkg/driver"
	"github.com/lioneljouin/devicenetwork/pkg/health"
	"github.com/lioneljouin/devicenetwork/pkg/host"
	"github.com/lioneljouin/devicenetwork/pkg/nri"
	"github.com/lioneljouin/devicenetwork/pkg/resolver"
	"github.com/lioneljouin/devicenetwork/pkg/store"
	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	kubeinformers "k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/klog/v2"
)

const (
	defaultInformerResyncPeriod = 30 * time.Second
)

type runOptions struct {
	pluginName     string
	pluginIndex    string
	podNetworkKind string
	DRADriverName  string
	NodeName       string
	healthAddress  string
	verbosity      int
}

func newCmdRun() *cobra.Command {
	runOpts := &runOptions{}

	cmd := &cobra.Command{
		Use:   "run",
		Short: "Run the devicenetwork controller",
		Long:  `Run the devicenetwork controller`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runOpts.run(cmd.Context())
		},
	}

	cmd.Flags().StringVar(
		&runOpts.pluginName,
		"plugin-name",
		"devicenetwork",
		"Plugin name to register to NRI.",
	)

	cmd.Flags().StringVar(
		&runOpts.pluginIndex,
		"plugin-index",
		"",
		"plugin index to register to NRI.",
	)

	cmd.Flags().StringVar(
		&runOpts.podNetworkKind,
		"pod-network-kind",
		"devicenetwork-io-devicenetwork",
		"Pod Network kind.",
	)

	cmd.Flags().StringVar(
		&runOpts.DRADriverName,
		"dra-driver-name",
		"devicenetwork.io",
		"DRA Driver Name.",
	)

	cmd.Flags().StringVar(
		&runOpts.NodeName,
		"node-name",
		"",
		"Node Name.",
	)

	cmd.Flags().StringVar(
		&runOpts.healthAddress,
		"health-address",
		"127.0.0.1:9753",
		"Address the health of the driver is served at, for the probes of the kubelet.",
	)

	cmd.Flags().IntVar(
		&runOpts.verbosity,
		"verbosity",
		0,
		"Log Level.",
	)

	return cmd
}

func (ro *runOptions) run(ctx context.Context) error {
	klog.InitFlags(nil)
	_ = flag.Set("v", fmt.Sprintf("%d", ro.verbosity))
	flag.Parse()

	clientCfg, err := rest.InClusterConfig()
	if err != nil {
		return fmt.Errorf("failed to InClusterConfig: %w", err)
	}

	deviceNetworkClient, err := devicenetworkclientset.NewForConfig(clientCfg)
	if err != nil {
		return fmt.Errorf("failed to NewForConfig: %w", err)
	}

	kubeClient, err := kubernetes.NewForConfig(clientCfg)
	if err != nil {
		return fmt.Errorf("failed to NewForConfig: %w", err)
	}

	deviceNetworkInformerFactory := devicenetworkinformers.NewSharedInformerFactory(deviceNetworkClient, defaultInformerResyncPeriod)
	nodeInformerFactory := kubeinformers.NewSharedInformerFactoryWithOptions(kubeClient, defaultInformerResyncPeriod, kubeinformers.WithTweakListOptions(func(options *metav1.ListOptions) {
		options.FieldSelector = fields.OneTermEqualSelector("metadata.name", ro.NodeName).String()
	}))
	resourceSliceInformerFactory := kubeinformers.NewSharedInformerFactoryWithOptions(kubeClient, defaultInformerResyncPeriod, kubeinformers.WithTweakListOptions(func(options *metav1.ListOptions) {
		options.FieldSelector = fields.AndSelectors(
			fields.OneTermEqualSelector("spec.driver", ro.DRADriverName),
			fields.OneTermEqualSelector("spec.nodeName", ro.NodeName),
		).String()
	}))

	deviceCache, err := host.NewDeviceCache(30 * time.Second)
	if err != nil {
		return fmt.Errorf("failed to create device cache: %w", err)
	}

	resolver, err := resolver.NewResolver(
		ro.podNetworkKind,
		resourceSliceInformerFactory.Resource().V1().ResourceSlices(),
		deviceNetworkInformerFactory.Devicenetwork().V1alpha1().DeviceNetworks(),
		deviceCache,
	)
	if err != nil {
		return fmt.Errorf("failed to create resolver: %w", err)
	}

	// The claims prepared before a restart are still the ones of running
	// pods, whose sandbox can be created again at any time.
	memoryStore := store.NewMemory()

	err = memoryStore.Restore(ctx, kubeClient, ro.DRADriverName, ro.NodeName)
	if err != nil {
		return fmt.Errorf("failed to restore the prepared resource claims: %w", err)
	}

	deviceConfigurators := map[v1alpha1.DeviceType]configurators.Configurator{
		v1alpha1.DeviceTypeMacvlan: &configurators.Macvlan{
			CommonConfigurator: &configurators.CommonConfigurator{},
		},
		v1alpha1.DeviceTypeHostDevice: &configurators.HostDevice{
			CommonConfigurator: &configurators.CommonConfigurator{},
		},
	}

	nriPlugin := nri.NewPlugin(
		ro.pluginName,
		ro.pluginIndex,
		ro.DRADriverName,
		memoryStore,
		deviceConfigurators,
	)

	draDriver, err := driver.Start(
		ctx,
		ro.podNetworkKind,
		ro.DRADriverName,
		ro.NodeName,
		kubeClient,
		memoryStore,
		resolver,
		deviceConfigurators,
	)
	if err != nil {
		return fmt.Errorf("failed to dra.Start: %w", err)
	}
	defer draDriver.Stop()

	deviceNetworkController, err := devicenetwork.NewController(
		ro.NodeName,
		ro.podNetworkKind,
		deviceNetworkInformerFactory.Devicenetwork().V1alpha1().DeviceNetworks(),
		nodeInformerFactory.Core().V1().Nodes(),
		deviceCache,
		draDriver.PublishResources,
		deviceConfigurators,
	)
	if err != nil {
		return fmt.Errorf("failed to create device network controller: %w", err)
	}

	// The driver is healthy while the kubelet, which sends it the claims to
	// prepare, and the container runtime, which sends it the pods to
	// configure, have it registered and get its answers.
	healthServer := health.NewServer(ro.healthAddress, map[string]health.Check{
		"DRA plugin": draDriver.Healthy,
		"NRI plugin": nriPlugin.Healthy,
	})

	deviceNetworkInformerFactory.Start(ctx.Done())
	nodeInformerFactory.Start(ctx.Done())
	resourceSliceInformerFactory.Start(ctx.Done())

	deviceNetworkInformerFactory.WaitForCacheSync(ctx.Done())
	nodeInformerFactory.WaitForCacheSync(ctx.Done())
	resourceSliceInformerFactory.WaitForCacheSync(ctx.Done())

	// The components depend on each other: when one stops, the others are
	// stopped and the process exits, for the kubelet to start it again.
	components, componentsCtx := errgroup.WithContext(ctx)

	for name, run := range map[string]func(context.Context) error{
		"Resolver":                 func(ctx context.Context) error { return resolver.Run(ctx, 1) },
		"Device cache":             func(ctx context.Context) error { return deviceCache.Run(ctx, 1) },
		"DeviceNetwork controller": func(ctx context.Context) error { return deviceNetworkController.Run(ctx, 1) },
		"NRI plugin":               nriPlugin.Run,
		"Health server":            healthServer.Run,
	} {
		components.Go(func() error {
			err := run(componentsCtx)

			// A component asked to stop has not failed, whatever it returns.
			stopping := componentsCtx.Err() != nil

			switch {
			case stopping:
				return nil //nolint:nilerr // an error while stopping is the result of stopping
			case err != nil:
				return fmt.Errorf("%s failed: %w", name, err)
			default:
				return fmt.Errorf("%s stopped unexpectedly", name)
			}
		})
	}

	return components.Wait() //nolint:wrapcheck // the errors are wrapped above
}
