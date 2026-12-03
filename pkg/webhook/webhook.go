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

// Package webhook serves the validating admission webhook of the
// DeviceNetwork API: the rules that need code, on top of those the API server
// applies from the CRD and from the ValidatingAdmissionPolicy.
package webhook

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/lioneljouin/devicenetwork/apis/v1alpha1"
	"github.com/lioneljouin/devicenetwork/apis/v1alpha1/validation"
	admissionv1 "k8s.io/api/admission/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ValidatePath is the path the handler is registered at.
const ValidatePath = "/validate-devicenetwork"

// maxRequestSize bounds what is read from a request: an object stored in the
// API server is smaller.
const maxRequestSize = 3 * 1024 * 1024

// NewHandler returns the handler of the admission requests for DeviceNetworks.
func NewHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(ValidatePath, serveValidate)

	return mux
}

func serveValidate(writer http.ResponseWriter, request *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(writer, request.Body, maxRequestSize))
	if err != nil {
		http.Error(writer, fmt.Sprintf("failed to read the request: %v", err), http.StatusBadRequest)
		return
	}

	review := &admissionv1.AdmissionReview{}

	err = json.Unmarshal(body, review)
	if err != nil || review.Request == nil {
		http.Error(writer, "the request is not an AdmissionReview", http.StatusBadRequest)
		return
	}

	review.Response = validate(review.Request)
	review.Response.UID = review.Request.UID
	review.Request = nil

	writer.Header().Set("Content-Type", "application/json")

	err = json.NewEncoder(writer).Encode(review)
	if err != nil {
		http.Error(writer, fmt.Sprintf("failed to write the response: %v", err), http.StatusInternalServerError)
	}
}

func validate(request *admissionv1.AdmissionRequest) *admissionv1.AdmissionResponse {
	// A deletion has no object to validate.
	if request.Operation == admissionv1.Delete {
		return &admissionv1.AdmissionResponse{Allowed: true}
	}

	deviceNetwork := &v1alpha1.DeviceNetwork{}

	err := json.Unmarshal(request.Object.Raw, deviceNetwork)
	if err != nil {
		return denied(fmt.Sprintf("the object is not a DeviceNetwork: %v", err))
	}

	err = validation.ValidateDeviceNetwork(deviceNetwork).ToAggregate()
	if err != nil {
		return denied(err.Error())
	}

	return &admissionv1.AdmissionResponse{Allowed: true}
}

func denied(message string) *admissionv1.AdmissionResponse {
	return &admissionv1.AdmissionResponse{
		Allowed: false,
		Result: &metav1.Status{
			Status:  metav1.StatusFailure,
			Message: message,
			Reason:  metav1.StatusReasonInvalid,
			Code:    http.StatusUnprocessableEntity,
		},
	}
}
