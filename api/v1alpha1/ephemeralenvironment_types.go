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

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// EphemeralEnvironmentSpec defines the desired state of EphemeralEnvironment
type EphemeralEnvironmentSpec struct {
	// GitRepo is the HTTPS URL of the frontend static website repository.
	// +kubebuilder:validation:Required
	GitRepo string `json:"gitRepo"`

	// Branch is the target git branch to check out and deploy.
	// +kubebuilder:validation:Required
	Branch string `json:"branch"`

	// ReplicaCount is the number of frontend web pods to spin up.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=10
	// +kubebuilder:default=1
	ReplicaCount int32 `json:"replicaCount,omitempty"`

	// TTLMinutes is the time-to-live duration in minutes before the sandbox environment automatically expires.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:default=60
	TTLMinutes int32 `json:"ttlMinutes,omitempty"`

	// RefreshTrigger can be set to any value to trigger a redeployment and pull the latest code.
	// Change this value (e.g., increment it or set to current timestamp) to refresh the website.
	// +optional
	RefreshTrigger string `json:"refreshTrigger,omitempty"`
}

// EphemeralEnvironmentStatus defines the observed state of EphemeralEnvironment
type EphemeralEnvironmentStatus struct {
	// Phase represents the current state of the environment (e.g., Pending, Deploying, Ready, Expired).
	Phase string `json:"phase,omitempty"`

	// URL is the external routing endpoint where the developer can access their preview website.
	URL string `json:"url,omitempty"`

	// CreatedAt is the timestamp when the underlying workloads were first successfully provisioned.
	CreatedAt string `json:"createdAt,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Phase",type="string",JSONPath=".status.phase",description="The current lifecycle phase of the sandbox"
// +kubebuilder:printcolumn:name="URL",type="string",JSONPath=".status.url",description="The public web entry point for the preview site"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// EphemeralEnvironment is the Schema for the ephemeralenvironments API
type EphemeralEnvironment struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   EphemeralEnvironmentSpec   `json:"spec,omitempty"`
	Status EphemeralEnvironmentStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// EphemeralEnvironmentList contains a list of EphemeralEnvironment
type EphemeralEnvironmentList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []EphemeralEnvironment `json:"items"`
}

func init() {
	SchemeBuilder.Register(&EphemeralEnvironment{}, &EphemeralEnvironmentList{})
}
