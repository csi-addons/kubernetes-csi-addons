/*
Copyright 2022 The Kubernetes-CSI-Addons Authors.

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
	"strings"
	"testing"

	csiaddonsv1alpha1 "github.com/csi-addons/kubernetes-csi-addons/api/csiaddons/v1alpha1"
	"github.com/csi-addons/kubernetes-csi-addons/internal/connection"
	"github.com/csi-addons/kubernetes-csi-addons/internal/controller/utils"
	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/log"
)

type mockObject struct {
	client.Object
	annotations map[string]string
}

func (m *mockObject) GetAnnotations() map[string]string {
	return m.annotations
}

func TestExtractOwnerNameFromPVCObj(t *testing.T) {
	type args struct {
		rawObj client.Object
	}
	boolTrue := true
	tests := []struct {
		name string
		args args
		want []string
	}{
		{
			name: "nil obj",
			args: args{
				rawObj: nil,
			},
			want: nil,
		},
		{
			name: "non reclaimSpaceCronJob obj",
			args: args{
				rawObj: &csiaddonsv1alpha1.ReclaimSpaceJob{
					ObjectMeta: metav1.ObjectMeta{
						OwnerReferences: []metav1.OwnerReference{
							{
								APIVersion: "v1",
								Kind:       "PersistentVolumeClaim",
								Name:       "owner",
								Controller: &boolTrue,
							},
						},
					},
				},
			},
			want: nil,
		},
		{
			name: "reclaimSpaceCron obj with pvc owner",
			args: args{
				rawObj: &csiaddonsv1alpha1.ReclaimSpaceCronJob{
					ObjectMeta: metav1.ObjectMeta{
						OwnerReferences: []metav1.OwnerReference{
							{
								APIVersion: "v1",
								Kind:       "PersistentVolumeClaim",
								Name:       "owner",
								Controller: &boolTrue,
							},
						},
					},
				},
			},
			want: []string{"owner"},
		},
		{
			name: "reclaimSpaceCron obj with pv owner",
			args: args{
				rawObj: &csiaddonsv1alpha1.ReclaimSpaceCronJob{
					ObjectMeta: metav1.ObjectMeta{
						OwnerReferences: []metav1.OwnerReference{
							{
								APIVersion: "v1",
								Kind:       "PersistentVolume",
								Name:       "owner",
								Controller: &boolTrue,
							},
						},
					},
				},
			},
			want: nil,
		},
		{
			name: "pvc obj with no owner",
			args: args{
				rawObj: &csiaddonsv1alpha1.ReclaimSpaceCronJob{
					ObjectMeta: metav1.ObjectMeta{
						OwnerReferences: []metav1.OwnerReference{},
					},
				},
			},
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := utils.ExtractOwnerNameFromPVCObj[*csiaddonsv1alpha1.ReclaimSpaceCronJob](tt.args.rawObj)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestGenerateCronJobName(t *testing.T) {
	type args struct {
		parentName string
	}
	tests := []struct {
		name string
		args args
		want string
	}{
		{
			name: "test 1",
			args: args{
				parentName: "sample",
			},
			want: "sample-",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := generateCronJobName(tt.args.parentName)
			assert.True(t, strings.HasPrefix(got, tt.want))
		})
	}
}

func TestGetScheduleFromAnnotation(t *testing.T) {
	type args struct {
		logger      *logr.Logger
		annotations map[string]string
	}
	logger := log.FromContext(context.TODO())
	tests := []struct {
		name  string
		args  args
		want  string
		want1 bool
	}{
		{
			name: "no scheduling annotation set",
			args: args{
				logger:      &logger,
				annotations: map[string]string{},
			},
			want:  "",
			want1: false,
		},
		{
			name: "valid scheduling annotation set",
			args: args{
				logger: &logger,
				annotations: map[string]string{
					csiaddonsv1alpha1.RsCronJobScheduleTimeAnnotation: "@weekly",
				},
			},
			want:  "@weekly",
			want1: true,
		},
		{
			name: "invalid scheduling annotation set",
			args: args{
				logger: &logger,
				annotations: map[string]string{
					csiaddonsv1alpha1.RsCronJobScheduleTimeAnnotation: "@daytime",
				},
			},
			want:  defaultSchedule,
			want1: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, got1 := getScheduleFromAnnotation(csiaddonsv1alpha1.RsCronJobScheduleTimeAnnotation, tt.args.logger, tt.args.annotations)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.want1, got1)
		})
	}
}

func TestDetermineScheduleAndRequeue(t *testing.T) {
	type args struct {
		pvcAnnotations map[string]string
		nsAnnotations  map[string]string
		scAnnotations  map[string]string
	}
	tests := []struct {
		name string
		args args
		want string
	}{
		{
			name: "pvc annotation set",
			args: args{
				pvcAnnotations: map[string]string{csiaddonsv1alpha1.RsCronJobScheduleTimeAnnotation: "@daily"},
			},
			want: "@daily",
		},
		{
			name: "sc annotation set",
			args: args{
				scAnnotations: map[string]string{csiaddonsv1alpha1.RsCronJobScheduleTimeAnnotation: "@monthly"},
			},
			want: "@monthly",
		},
		{
			name: "pvc & sc annotation set",
			args: args{
				pvcAnnotations: map[string]string{csiaddonsv1alpha1.RsCronJobScheduleTimeAnnotation: "@daily"},
				scAnnotations:  map[string]string{csiaddonsv1alpha1.RsCronJobScheduleTimeAnnotation: "@weekly"},
			},
			want: "@daily",
		},
	}

	ctx := context.TODO()
	logger := logr.Discard()
	client := fake.NewClientBuilder().Build()
	driverName := "test-driver"

	ns := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: "test-namespace",
		},
	}
	sc := &storagev1.StorageClass{
		ObjectMeta: metav1.ObjectMeta{
			Name: "test-sc",
		},
	}
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-pvc",
			Namespace: ns.Name,
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			StorageClassName: &sc.Name,
		},
	}

	r := &PersistentVolumeClaimReconciler{
		Client:             client,
		ConnPool:           connection.NewConnectionPool(0),
		SchedulePrecedence: "pvc-first",
	}

	// Create the namespace, storage class, and PVC
	err := r.Create(ctx, ns)
	assert.NoError(t, err)
	err = r.Create(ctx, sc)
	assert.NoError(t, err)
	err = r.Create(ctx, pvc)
	assert.NoError(t, err)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pvc.Annotations = tt.args.pvcAnnotations
			ns.Annotations = tt.args.nsAnnotations
			sc.Annotations = tt.args.scAnnotations

			err = r.Update(ctx, ns)
			assert.NoError(t, err)
			err = r.Update(ctx, sc)
			assert.NoError(t, err)
			err = r.Update(ctx, pvc)
			assert.NoError(t, err)

			schedule, error := r.determineScheduleAndRequeue(ctx, &logger, pvc, driverName, csiaddonsv1alpha1.RsCronJobScheduleTimeAnnotation)
			assert.NoError(t, error)
			assert.Equal(t, tt.want, schedule)
		})
	}

	// A driver listed in the namespace /drivers annotation supports the
	// operation even when its sidecar is not registered in the connection
	// pool yet, so the request must be requeued instead of being treated as
	// "driver does not support the capability".
	t.Run("namespace drivers annotation with unregistered driver requeues", func(t *testing.T) {
		pvc.Annotations = nil
		sc.Annotations = nil
		ns.Annotations = map[string]string{
			csiaddonsv1alpha1.RsCronJobScheduleTimeAnnotation: "@daily",
			rsCSIAddonsDriverAnnotation:                       driverName,
		}

		err = r.Update(ctx, ns)
		assert.NoError(t, err)
		err = r.Update(ctx, sc)
		assert.NoError(t, err)
		err = r.Update(ctx, pvc)
		assert.NoError(t, err)

		schedule, err := r.determineScheduleAndRequeue(ctx, &logger, pvc, driverName, csiaddonsv1alpha1.RsCronJobScheduleTimeAnnotation)
		assert.ErrorIs(t, err, utils.ErrConnNotFoundRequeueNeeded)
		assert.Equal(t, "", schedule)
	})

	// Without the driver in the namespace /drivers annotation, the driver is
	// considered unsupported and the request must not be requeued.
	t.Run("namespace schedule annotation without drivers annotation", func(t *testing.T) {
		pvc.Annotations = nil
		sc.Annotations = nil
		ns.Annotations = map[string]string{
			csiaddonsv1alpha1.RsCronJobScheduleTimeAnnotation: "@daily",
		}

		err = r.Update(ctx, ns)
		assert.NoError(t, err)
		err = r.Update(ctx, sc)
		assert.NoError(t, err)
		err = r.Update(ctx, pvc)
		assert.NoError(t, err)

		schedule, err := r.determineScheduleAndRequeue(ctx, &logger, pvc, driverName, csiaddonsv1alpha1.RsCronJobScheduleTimeAnnotation)
		assert.ErrorIs(t, err, utils.ErrScheduleNotFound)
		assert.Equal(t, "", schedule)
	})

	t.Run("empty StorageClassName for static pv", func(t *testing.T) {
		emptyScName := ""
		pvc.Spec.StorageClassName = &emptyScName
		pvc.Annotations = nil
		schedule, error := r.determineScheduleAndRequeue(ctx, &logger, pvc, driverName, csiaddonsv1alpha1.RsCronJobScheduleTimeAnnotation)
		assert.ErrorIs(t, error, utils.ErrScheduleNotFound)
		assert.Equal(t, "", schedule)
	})

	// test for StorageClassName not found
	t.Run("StorageClassName not found", func(t *testing.T) {
		sc.Name = "non-existent-sc"
		pvc.Spec.StorageClassName = &sc.Name
		pvc.Annotations = nil
		schedule, error := r.determineScheduleAndRequeue(ctx, &logger, pvc, driverName, csiaddonsv1alpha1.RsCronJobScheduleTimeAnnotation)
		assert.ErrorIs(t, error, utils.ErrScheduleNotFound)
		assert.Equal(t, "", schedule)
	})

	// test for StorageClassName is nil
	t.Run("StorageClassName is nil", func(t *testing.T) {
		pvc.Spec.StorageClassName = nil
		pvc.Annotations = nil
		schedule, error := r.determineScheduleAndRequeue(ctx, &logger, pvc, driverName, csiaddonsv1alpha1.RsCronJobScheduleTimeAnnotation)
		assert.ErrorIs(t, error, utils.ErrScheduleNotFound)
		assert.Equal(t, "", schedule)
	})
}

func TestCreateAnnotationPredicate(t *testing.T) {
	tests := []struct {
		name           string
		oldAnnotations map[string]string
		newAnnotations map[string]string
		annotations    []string
		expected       bool
	}{
		{
			name:           "No change in specified annotations",
			oldAnnotations: map[string]string{"key1": "value1", "key2": "value2"},
			newAnnotations: map[string]string{"key1": "value1", "key2": "value2"},
			annotations:    []string{"key1", "key2"},
			expected:       false,
		},
		{
			name:           "Change in specified annotation",
			oldAnnotations: map[string]string{"key1": "value1", "key2": "value2"},
			newAnnotations: map[string]string{"key1": "newvalue1", "key2": "value2"},
			annotations:    []string{"key1"},
			expected:       true,
		},
		{
			name:           "Change in unspecified annotation",
			oldAnnotations: map[string]string{"key1": "value1", "key2": "value2"},
			newAnnotations: map[string]string{"key1": "value1", "key2": "newvalue2"},
			annotations:    []string{"key1"},
			expected:       false,
		},
		{
			name:           "New annotation added",
			oldAnnotations: map[string]string{"key1": "value1"},
			newAnnotations: map[string]string{"key1": "value1", "key2": "value2"},
			annotations:    []string{"key1", "key2"},
			expected:       true,
		},
		{
			name:           "Specified annotation removed",
			oldAnnotations: map[string]string{"key1": "value1", "key2": "value2"},
			newAnnotations: map[string]string{"key1": "value1"},
			annotations:    []string{"key1", "key2"},
			expected:       true,
		},
		{
			name:           "Empty annotations list",
			oldAnnotations: map[string]string{"key1": "value1", "key2": "value2"},
			newAnnotations: map[string]string{"key1": "newvalue1", "key2": "newvalue2"},
			annotations:    []string{},
			expected:       false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			predicate := createAnnotationPredicate(tt.annotations...)
			result := predicate.UpdateFunc(event.UpdateEvent{
				ObjectOld: &mockObject{annotations: tt.oldAnnotations},
				ObjectNew: &mockObject{annotations: tt.newAnnotations},
			})
			if result != tt.expected {
				t.Errorf("CreateAnnotationPredicate() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestConstructKRCronJob(t *testing.T) {
	failedJobHistoryLimit := utils.DefaultFailedJobsHistoryLimit
	successfulJobsHistoryLimit := utils.DefaultSuccessfulJobsHistoryLimit
	tests := []struct {
		name      string
		cronName  string
		namespace string
		schedule  string
		pvcName   string
		expected  *csiaddonsv1alpha1.EncryptionKeyRotationCronJob
	}{
		{
			name:      "Basic KR CronJob",
			cronName:  "test-kr-cron",
			namespace: "default",
			schedule:  "0 1 * * *",
			pvcName:   "test-pvc",
			expected: &csiaddonsv1alpha1.EncryptionKeyRotationCronJob{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-kr-cron",
					Namespace: "default",
					Annotations: map[string]string{
						csiaddonsv1alpha1.CSIAddonsStateAnnotation: csiaddonsv1alpha1.CSIAddonsStateManaged,
					},
				},
				Spec: csiaddonsv1alpha1.EncryptionKeyRotationCronJobSpec{
					Schedule: "0 1 * * *",
					JobSpec: csiaddonsv1alpha1.EncryptionKeyRotationJobTemplateSpec{
						Spec: csiaddonsv1alpha1.EncryptionKeyRotationJobSpec{
							Target: csiaddonsv1alpha1.TargetSpec{
								PersistentVolumeClaim: "test-pvc",
							},
							BackoffLimit:         defaultBackoffLimit,
							RetryDeadlineSeconds: defaultRetryDeadlineSeconds,
						},
					},
					FailedJobsHistoryLimit:     &failedJobHistoryLimit,
					SuccessfulJobsHistoryLimit: &successfulJobsHistoryLimit,
				},
			},
		},
		{
			name:      "KR CronJob with empty schedule",
			cronName:  "empty-schedule-cron",
			namespace: "kube-system",
			schedule:  "",
			pvcName:   "data-pvc",
			expected: &csiaddonsv1alpha1.EncryptionKeyRotationCronJob{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "empty-schedule-cron",
					Namespace: "kube-system",
					Annotations: map[string]string{
						csiaddonsv1alpha1.CSIAddonsStateAnnotation: csiaddonsv1alpha1.CSIAddonsStateManaged,
					},
				},
				Spec: csiaddonsv1alpha1.EncryptionKeyRotationCronJobSpec{
					Schedule: "",
					JobSpec: csiaddonsv1alpha1.EncryptionKeyRotationJobTemplateSpec{
						Spec: csiaddonsv1alpha1.EncryptionKeyRotationJobSpec{
							Target: csiaddonsv1alpha1.TargetSpec{
								PersistentVolumeClaim: "data-pvc",
							},
							BackoffLimit:         defaultBackoffLimit,
							RetryDeadlineSeconds: defaultRetryDeadlineSeconds,
						},
					},
					FailedJobsHistoryLimit:     &failedJobHistoryLimit,
					SuccessfulJobsHistoryLimit: &successfulJobsHistoryLimit,
				},
			},
		},
		{
			name:      "KR CronJob with special characters",
			cronName:  "special-!@#$%^&*()-cron",
			namespace: "test-ns",
			schedule:  "*/5 * * * *",
			pvcName:   "pvc-with-special-chars-!@#$%^&*()",
			expected: &csiaddonsv1alpha1.EncryptionKeyRotationCronJob{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "special-!@#$%^&*()-cron",
					Namespace: "test-ns",
					Annotations: map[string]string{
						csiaddonsv1alpha1.CSIAddonsStateAnnotation: csiaddonsv1alpha1.CSIAddonsStateManaged,
					},
				},
				Spec: csiaddonsv1alpha1.EncryptionKeyRotationCronJobSpec{
					Schedule: "*/5 * * * *",
					JobSpec: csiaddonsv1alpha1.EncryptionKeyRotationJobTemplateSpec{
						Spec: csiaddonsv1alpha1.EncryptionKeyRotationJobSpec{
							Target: csiaddonsv1alpha1.TargetSpec{
								PersistentVolumeClaim: "pvc-with-special-chars-!@#$%^&*()",
							},
							BackoffLimit:         defaultBackoffLimit,
							RetryDeadlineSeconds: defaultRetryDeadlineSeconds,
						},
					},
					FailedJobsHistoryLimit:     &failedJobHistoryLimit,
					SuccessfulJobsHistoryLimit: &successfulJobsHistoryLimit,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := constructKRCronJob(tt.cronName, tt.namespace, tt.schedule, tt.pvcName)
			assert.Equal(t, tt.expected, result)
		})
	}
}
func TestConstructRSCronJob(t *testing.T) {
	failedJobHistoryLimit := utils.DefaultFailedJobsHistoryLimit
	successfulJobsHistoryLimit := utils.DefaultSuccessfulJobsHistoryLimit
	tests := []struct {
		name      string
		cronName  string
		namespace string
		schedule  string
		pvcName   string
		expected  *csiaddonsv1alpha1.ReclaimSpaceCronJob
	}{
		{
			name:      "Basic RS CronJob",
			cronName:  "test-rs-cron",
			namespace: "default",
			schedule:  "0 2 * * *",
			pvcName:   "test-pvc",
			expected: &csiaddonsv1alpha1.ReclaimSpaceCronJob{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-rs-cron",
					Namespace: "default",
					Annotations: map[string]string{
						csiaddonsv1alpha1.CSIAddonsStateAnnotation: csiaddonsv1alpha1.CSIAddonsStateManaged,
					},
				},
				Spec: csiaddonsv1alpha1.ReclaimSpaceCronJobSpec{
					Schedule: "0 2 * * *",
					JobSpec: csiaddonsv1alpha1.ReclaimSpaceJobTemplateSpec{
						Spec: csiaddonsv1alpha1.ReclaimSpaceJobSpec{
							Target: csiaddonsv1alpha1.TargetSpec{
								PersistentVolumeClaim: "test-pvc",
							},
							Operations:           csiaddonsv1alpha1.DefaultReclaimSpaceOperations(),
							BackoffLimit:         defaultBackoffLimit,
							RetryDeadlineSeconds: defaultRetryDeadlineSeconds,
						},
					},
					FailedJobsHistoryLimit:     &failedJobHistoryLimit,
					SuccessfulJobsHistoryLimit: &successfulJobsHistoryLimit,
				},
			},
		},
		{
			name:      "RS CronJob with empty schedule",
			cronName:  "empty-schedule-cron",
			namespace: "kube-system",
			schedule:  "",
			pvcName:   "data-pvc",
			expected: &csiaddonsv1alpha1.ReclaimSpaceCronJob{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "empty-schedule-cron",
					Namespace: "kube-system",
					Annotations: map[string]string{
						csiaddonsv1alpha1.CSIAddonsStateAnnotation: csiaddonsv1alpha1.CSIAddonsStateManaged,
					},
				},
				Spec: csiaddonsv1alpha1.ReclaimSpaceCronJobSpec{
					Schedule: "",
					JobSpec: csiaddonsv1alpha1.ReclaimSpaceJobTemplateSpec{
						Spec: csiaddonsv1alpha1.ReclaimSpaceJobSpec{
							Target: csiaddonsv1alpha1.TargetSpec{
								PersistentVolumeClaim: "data-pvc",
							},
							Operations:           csiaddonsv1alpha1.DefaultReclaimSpaceOperations(),
							BackoffLimit:         defaultBackoffLimit,
							RetryDeadlineSeconds: defaultRetryDeadlineSeconds,
						},
					},
					FailedJobsHistoryLimit:     &failedJobHistoryLimit,
					SuccessfulJobsHistoryLimit: &successfulJobsHistoryLimit,
				},
			},
		},
		{
			name:      "RS CronJob with special characters",
			cronName:  "special-!@#$%^&*()-cron",
			namespace: "test-ns",
			schedule:  "*/10 * * * *",
			pvcName:   "pvc-with-special-chars-!@#$%^&*()",
			expected: &csiaddonsv1alpha1.ReclaimSpaceCronJob{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "special-!@#$%^&*()-cron",
					Namespace: "test-ns",
					Annotations: map[string]string{
						csiaddonsv1alpha1.CSIAddonsStateAnnotation: csiaddonsv1alpha1.CSIAddonsStateManaged,
					},
				},
				Spec: csiaddonsv1alpha1.ReclaimSpaceCronJobSpec{
					Schedule: "*/10 * * * *",
					JobSpec: csiaddonsv1alpha1.ReclaimSpaceJobTemplateSpec{
						Spec: csiaddonsv1alpha1.ReclaimSpaceJobSpec{
							Target: csiaddonsv1alpha1.TargetSpec{
								PersistentVolumeClaim: "pvc-with-special-chars-!@#$%^&*()",
							},
							Operations:           csiaddonsv1alpha1.DefaultReclaimSpaceOperations(),
							BackoffLimit:         defaultBackoffLimit,
							RetryDeadlineSeconds: defaultRetryDeadlineSeconds,
						},
					},
					FailedJobsHistoryLimit:     &failedJobHistoryLimit,
					SuccessfulJobsHistoryLimit: &successfulJobsHistoryLimit,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := constructRSCronJob(tt.cronName, tt.namespace, tt.schedule, tt.pvcName)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestCreatePatchBytes(t *testing.T) {
	tests := []struct {
		name        string
		annotations map[string]string
		expected    string
		expectError bool
	}{
		{
			name:        "Empty annotations",
			annotations: map[string]string{},
			expected:    `{"metadata":{"annotations":{}}}`,
			expectError: false,
		},
		{
			name: "Single annotation",
			annotations: map[string]string{
				"key1": "value1",
			},
			expected:    `{"metadata":{"annotations":{"key1":"value1"}}}`,
			expectError: false,
		},
		{
			name: "Multiple annotations",
			annotations: map[string]string{
				"key1": "value1",
				"key2": "value2",
				"key3": "value3",
			},
			expected:    `{"metadata":{"annotations":{"key1":"value1","key2":"value2","key3":"value3"}}}`,
			expectError: false,
		},
		{
			name: "Annotations with special characters",
			annotations: map[string]string{
				"key-with-dash":       "value-with-dash",
				"key_with_underscore": "value_with_underscore",
				"key.with.dots":       "value.with.dots",
			},
			expected:    `{"metadata":{"annotations":{"key-with-dash":"value-with-dash","key.with.dots":"value.with.dots","key_with_underscore":"value_with_underscore"}}}`,
			expectError: false,
		},
		{
			name: "Annotations with empty values",
			annotations: map[string]string{
				"empty1": "",
				"empty2": "",
				"key3":   "value3",
			},
			expected:    `{"metadata":{"annotations":{"empty1":"","empty2":"","key3":"value3"}}}`,
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			patch, err := createPatchBytesForAnnotations(tt.annotations)

			if tt.expectError {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
				assert.JSONEq(t, tt.expected, string(patch))
			}
		})
	}
}
func TestAnnotationValueMissingOrDiff(t *testing.T) {
	tests := []struct {
		name           string
		scAnnotations  map[string]string
		pvcAnnotations map[string]string
		keys           []string
		expected       bool
	}{
		{
			name:           "SC has annotation, PVC doesn't",
			scAnnotations:  map[string]string{"key1": "value1"},
			pvcAnnotations: map[string]string{},
			keys:           []string{"key1"},
			expected:       true,
		},
		{
			name:           "SC and PVC have different values",
			scAnnotations:  map[string]string{"key1": "value1"},
			pvcAnnotations: map[string]string{"key1": "value2"},
			keys:           []string{"key1"},
			expected:       true,
		},
		{
			name:           "SC and PVC have same values",
			scAnnotations:  map[string]string{"key1": "value1"},
			pvcAnnotations: map[string]string{"key1": "value1"},
			keys:           []string{"key1"},
			expected:       false,
		},
		{
			name:           "SC doesn't have annotation",
			scAnnotations:  map[string]string{},
			pvcAnnotations: map[string]string{"key1": "value1"},
			keys:           []string{"key1"},
			expected:       false,
		},
		{
			name:           "Multiple keys, one missing",
			scAnnotations:  map[string]string{"key1": "value1", "key2": "value2"},
			pvcAnnotations: map[string]string{"key1": "value1"},
			keys:           []string{"key1", "key2"},
			expected:       true,
		},
		{
			name:           "Multiple keys, all present but one different",
			scAnnotations:  map[string]string{"key1": "value1", "key2": "value2"},
			pvcAnnotations: map[string]string{"key1": "value1", "key2": "differentValue"},
			keys:           []string{"key1", "key2"},
			expected:       true,
		},
		{
			name:           "Empty keys slice",
			scAnnotations:  map[string]string{"key1": "value1"},
			pvcAnnotations: map[string]string{"key1": "value1"},
			keys:           []string{},
			expected:       false,
		},
		{
			name:           "Key not in either annotation",
			scAnnotations:  map[string]string{"key1": "value1"},
			pvcAnnotations: map[string]string{"key1": "value1"},
			keys:           []string{"key2"},
			expected:       false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := annotationValueMissingOrDiff(tt.scAnnotations, tt.pvcAnnotations, tt.keys)
			assert.Equal(t, tt.expected, result)
		})
	}
}
