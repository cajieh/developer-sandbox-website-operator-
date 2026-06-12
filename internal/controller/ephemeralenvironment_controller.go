/*
Copyright 2026.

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

package controller

import (
	"context"
	"fmt"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	routev1 "github.com/openshift/api/route/v1"

	developerv1alpha1 "github.com/cajieh/developer-sandbox-website-operator/api/v1alpha1"
)

// EphemeralEnvironmentReconciler reconciles a EphemeralEnvironment object
type EphemeralEnvironmentReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=developer.example.com,resources=ephemeralenvironments,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=developer.example.com,resources=ephemeralenvironments/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=developer.example.com,resources=ephemeralenvironments/finalizers,verbs=update
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=core,resources=services,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=route.openshift.io,resources=routes,verbs=get;list;watch;create;update;patch;delete

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
func (r *EphemeralEnvironmentReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	// Fetch the EphemeralEnvironment instance
	ephemeralEnv := &developerv1alpha1.EphemeralEnvironment{}
	err := r.Get(ctx, req.NamespacedName, ephemeralEnv)
	if err != nil {
		if errors.IsNotFound(err) {
			log.Info("EphemeralEnvironment resource not found. Ignoring since object must be deleted")
			return ctrl.Result{}, nil
		}
		log.Error(err, "Failed to get EphemeralEnvironment")
		return ctrl.Result{}, err
	}

	// Check if the environment has expired based on TTL
	if ephemeralEnv.Status.CreatedAt != "" {
		createdAt, err := time.Parse(time.RFC3339, ephemeralEnv.Status.CreatedAt)
		if err == nil {
			ttl := time.Duration(ephemeralEnv.Spec.TTLMinutes) * time.Minute
			if time.Since(createdAt) > ttl {
				log.Info("EphemeralEnvironment has expired, deleting")
				ephemeralEnv.Status.Phase = "Expired"
				if err := r.Status().Update(ctx, ephemeralEnv); err != nil {
					log.Error(err, "Failed to update status to Expired")
				}
				// Delete the resource
				if err := r.Delete(ctx, ephemeralEnv); err != nil {
					log.Error(err, "Failed to delete expired EphemeralEnvironment")
					return ctrl.Result{}, err
				}
				return ctrl.Result{}, nil
			}
		}
	}

	// Update status to Deploying if not already set
	if ephemeralEnv.Status.Phase == "" {
		ephemeralEnv.Status.Phase = "Pending"
		if err := r.Status().Update(ctx, ephemeralEnv); err != nil {
			log.Error(err, "Failed to update status to Pending")
			return ctrl.Result{}, err
		}
	}

	// Create or update the Deployment
	deployment, err := r.reconcileDeployment(ctx, ephemeralEnv)
	if err != nil {
		log.Error(err, "Failed to reconcile Deployment")
		return ctrl.Result{}, err
	}

	// Create or update the Service
	service, err := r.reconcileService(ctx, ephemeralEnv)
	if err != nil {
		log.Error(err, "Failed to reconcile Service")
		return ctrl.Result{}, err
	}

	// Create or update the Route
	route, err := r.reconcileRoute(ctx, ephemeralEnv, service)
	if err != nil {
		log.Error(err, "Failed to reconcile Route")
		return ctrl.Result{}, err
	}

	// Update status
	if err := r.updateStatus(ctx, ephemeralEnv, deployment, route); err != nil {
		log.Error(err, "Failed to update status")
		return ctrl.Result{}, err
	}

	// Requeue to check TTL expiration
	ttl := time.Duration(ephemeralEnv.Spec.TTLMinutes) * time.Minute
	return ctrl.Result{RequeueAfter: ttl / 2}, nil
}

func (r *EphemeralEnvironmentReconciler) reconcileDeployment(ctx context.Context, env *developerv1alpha1.EphemeralEnvironment) (*appsv1.Deployment, error) {
	log := logf.FromContext(ctx)

	deploymentName := env.Name
	deployment := &appsv1.Deployment{}

	err := r.Get(ctx, types.NamespacedName{Name: deploymentName, Namespace: env.Namespace}, deployment)
	if err != nil && errors.IsNotFound(err) {
		// Create new Deployment
		deployment = r.newDeployment(env)
		if err := controllerutil.SetControllerReference(env, deployment, r.Scheme); err != nil {
			return nil, err
		}
		log.Info("Creating Deployment", "Deployment.Namespace", deployment.Namespace, "Deployment.Name", deployment.Name)
		if err := r.Create(ctx, deployment); err != nil {
			return nil, err
		}
		return deployment, nil
	} else if err != nil {
		return nil, err
	}

	// Check if deployment needs update (replicas or spec changes)
	needsUpdate := false

	if *deployment.Spec.Replicas != env.Spec.ReplicaCount {
		deployment.Spec.Replicas = &env.Spec.ReplicaCount
		needsUpdate = true
	}

	// Check if pod template annotations changed (git repo, branch, or refresh trigger)
	currentAnnotations := deployment.Spec.Template.Annotations
	if currentAnnotations == nil {
		currentAnnotations = make(map[string]string)
	}

	if currentAnnotations["ephemeral-environment/git-repo"] != env.Spec.GitRepo ||
		currentAnnotations["ephemeral-environment/branch"] != env.Spec.Branch ||
		currentAnnotations["ephemeral-environment/refresh-trigger"] != env.Spec.RefreshTrigger {
		// Update pod template to trigger rolling restart
		deployment.Spec.Template.Annotations = map[string]string{
			"ephemeral-environment/git-repo":        env.Spec.GitRepo,
			"ephemeral-environment/branch":          env.Spec.Branch,
			"ephemeral-environment/refresh-trigger": env.Spec.RefreshTrigger,
		}
		// Also update the git clone command
		deployment.Spec.Template.Spec.InitContainers[0].Command = []string{
			"sh",
			"-c",
			fmt.Sprintf("git clone --branch %s --single-branch %s /workspace", env.Spec.Branch, env.Spec.GitRepo),
		}
		needsUpdate = true
	}

	if needsUpdate {
		log.Info("Updating Deployment", "Deployment.Namespace", deployment.Namespace, "Deployment.Name", deployment.Name)
		if err := r.Update(ctx, deployment); err != nil {
			return nil, err
		}
	}

	return deployment, nil
}

func (r *EphemeralEnvironmentReconciler) newDeployment(env *developerv1alpha1.EphemeralEnvironment) *appsv1.Deployment {
	labels := map[string]string{
		"app":                          env.Name,
		"app.kubernetes.io/name":       env.Name,
		"app.kubernetes.io/managed-by": "ephemeral-environment-operator",
	}

	// Annotations to trigger pod restart when spec changes
	podAnnotations := map[string]string{
		"ephemeral-environment/git-repo":        env.Spec.GitRepo,
		"ephemeral-environment/branch":          env.Spec.Branch,
		"ephemeral-environment/refresh-trigger": env.Spec.RefreshTrigger,
	}

	replicas := env.Spec.ReplicaCount
	if replicas == 0 {
		replicas = 1
	}

	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      env.Name,
			Namespace: env.Namespace,
			Labels:    labels,
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{
				MatchLabels: labels,
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels:      labels,
					Annotations: podAnnotations,
				},
				Spec: corev1.PodSpec{
					InitContainers: []corev1.Container{
						{
							Name:  "git-clone",
							Image: "alpine/git:latest",
							Command: []string{
								"sh",
								"-c",
								fmt.Sprintf("git clone --branch %s --single-branch %s /workspace", env.Spec.Branch, env.Spec.GitRepo),
							},
							VolumeMounts: []corev1.VolumeMount{
								{
									Name:      "website-content",
									MountPath: "/workspace",
								},
							},
						},
					},
					Containers: []corev1.Container{
						{
							Name:  "nginx",
							Image: "nginx:alpine",
							Ports: []corev1.ContainerPort{
								{
									ContainerPort: 80,
									Protocol:      corev1.ProtocolTCP,
								},
							},
							VolumeMounts: []corev1.VolumeMount{
								{
									Name:      "website-content",
									MountPath: "/usr/share/nginx/html",
								},
							},
						},
					},
					Volumes: []corev1.Volume{
						{
							Name: "website-content",
							VolumeSource: corev1.VolumeSource{
								EmptyDir: &corev1.EmptyDirVolumeSource{},
							},
						},
					},
				},
			},
		},
	}
}

func (r *EphemeralEnvironmentReconciler) reconcileService(ctx context.Context, env *developerv1alpha1.EphemeralEnvironment) (*corev1.Service, error) {
	log := logf.FromContext(ctx)

	serviceName := env.Name
	service := &corev1.Service{}

	err := r.Get(ctx, types.NamespacedName{Name: serviceName, Namespace: env.Namespace}, service)
	if err != nil && errors.IsNotFound(err) {
		// Create new Service
		service = r.newService(env)
		if err := controllerutil.SetControllerReference(env, service, r.Scheme); err != nil {
			return nil, err
		}
		log.Info("Creating Service", "Service.Namespace", service.Namespace, "Service.Name", service.Name)
		if err := r.Create(ctx, service); err != nil {
			return nil, err
		}
		return service, nil
	} else if err != nil {
		return nil, err
	}

	return service, nil
}

func (r *EphemeralEnvironmentReconciler) newService(env *developerv1alpha1.EphemeralEnvironment) *corev1.Service {
	labels := map[string]string{
		"app":                          env.Name,
		"app.kubernetes.io/name":       env.Name,
		"app.kubernetes.io/managed-by": "ephemeral-environment-operator",
	}

	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      env.Name,
			Namespace: env.Namespace,
			Labels:    labels,
		},
		Spec: corev1.ServiceSpec{
			Selector: map[string]string{
				"app": env.Name,
			},
			Ports: []corev1.ServicePort{
				{
					Name:       "http",
					Port:       80,
					TargetPort: intstr.FromInt(80),
					Protocol:   corev1.ProtocolTCP,
				},
			},
			Type: corev1.ServiceTypeClusterIP,
		},
	}
}

func (r *EphemeralEnvironmentReconciler) reconcileRoute(ctx context.Context, env *developerv1alpha1.EphemeralEnvironment, service *corev1.Service) (*routev1.Route, error) {
	log := logf.FromContext(ctx)

	routeName := env.Name
	route := &routev1.Route{}

	err := r.Get(ctx, types.NamespacedName{Name: routeName, Namespace: env.Namespace}, route)
	if err != nil && errors.IsNotFound(err) {
		// Create new Route
		route = r.newRoute(env, service)
		if err := controllerutil.SetControllerReference(env, route, r.Scheme); err != nil {
			return nil, err
		}
		log.Info("Creating Route", "Route.Namespace", route.Namespace, "Route.Name", route.Name)
		if err := r.Create(ctx, route); err != nil {
			return nil, err
		}
		return route, nil
	} else if err != nil {
		return nil, err
	}

	return route, nil
}

func (r *EphemeralEnvironmentReconciler) newRoute(env *developerv1alpha1.EphemeralEnvironment, service *corev1.Service) *routev1.Route {
	labels := map[string]string{
		"app":                          env.Name,
		"app.kubernetes.io/name":       env.Name,
		"app.kubernetes.io/managed-by": "ephemeral-environment-operator",
	}

	weight := int32(100)

	return &routev1.Route{
		ObjectMeta: metav1.ObjectMeta{
			Name:      env.Name,
			Namespace: env.Namespace,
			Labels:    labels,
		},
		Spec: routev1.RouteSpec{
			To: routev1.RouteTargetReference{
				Kind:   "Service",
				Name:   service.Name,
				Weight: &weight,
			},
			Port: &routev1.RoutePort{
				TargetPort: intstr.FromInt(80),
			},
			TLS: &routev1.TLSConfig{
				Termination:                   routev1.TLSTerminationEdge,
				InsecureEdgeTerminationPolicy: routev1.InsecureEdgeTerminationPolicyRedirect,
			},
		},
	}
}

func (r *EphemeralEnvironmentReconciler) updateStatus(ctx context.Context, env *developerv1alpha1.EphemeralEnvironment, deployment *appsv1.Deployment, route *routev1.Route) error {
	// Set CreatedAt if not already set
	if env.Status.CreatedAt == "" {
		env.Status.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}

	// Update URL from Route
	if route.Spec.Host != "" {
		env.Status.URL = fmt.Sprintf("https://%s", route.Spec.Host)
	}

	// Update Phase based on deployment status
	if deployment.Status.ReadyReplicas == *deployment.Spec.Replicas && deployment.Status.ReadyReplicas > 0 {
		env.Status.Phase = "Ready"
	} else if deployment.Status.ReadyReplicas > 0 {
		env.Status.Phase = "Deploying"
	} else {
		env.Status.Phase = "Pending"
	}

	return r.Status().Update(ctx, env)
}

// SetupWithManager sets up the controller with the Manager.
func (r *EphemeralEnvironmentReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&developerv1alpha1.EphemeralEnvironment{}).
		Owns(&appsv1.Deployment{}).
		Owns(&corev1.Service{}).
		Owns(&routev1.Route{}).
		Named("ephemeralenvironment").
		Complete(r)
}
