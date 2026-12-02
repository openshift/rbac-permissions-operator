// DO NOT REMOVE TAGS BELOW. IF ANY NEW TEST FILES ARE CREATED UNDER /osde2e, PLEASE ADD THESE TAGS TO THEM IN ORDER TO BE EXCLUDED FROM UNIT TESTS.
//go:build osde2e
// +build osde2e

package osde2etests

import (
	"context"
	"fmt"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	managedv1alpha1 "github.com/openshift/rbac-permissions-operator/api/v1alpha1"
	"github.com/openshift/rbac-permissions-operator/config"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	crclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
)

var _ = ginkgo.Describe("rbac-permissions-operator", ginkgo.Ordered, func() {
	var (
		client                *E2EClient
		namespace             = config.OperatorNamespace
		deploymentName        = config.OperatorName
		configMapLockfileName = deploymentName + "-lock"
	)
	ginkgo.BeforeAll(func() {
		log.SetLogger(ginkgo.GinkgoLogr)
		var err error
		client, err = NewE2EClient(ginkgo.GinkgoLogr, WithScheme(managedv1alpha1.AddToScheme))
		Expect(err).ShouldNot(HaveOccurred(), "NewE2EClient error")
	})

	ginkgo.It("is installed", func(ctx context.Context) {
		ginkgo.By("checking the namespace exists")
		err := client.Get(ctx, namespace, "", &corev1.Namespace{})
		Expect(err).ShouldNot(HaveOccurred(), "namespace %s not found", namespace)

		ginkgo.By("checking the configmap lockfile exists")
		err = client.Get(ctx, configMapLockfileName, namespace, &corev1.ConfigMap{})
		Expect(err).ShouldNot(HaveOccurred(), "configmap lockfile %s not found", configMapLockfileName)

		ginkgo.By("checking the clusterrole exists")
		err = client.Get(ctx, deploymentName+"-cluster-admin", "", &rbacv1.ClusterRole{})
		Expect(err).ShouldNot(HaveOccurred(), "clusterrole %s-cluster-admin not found", deploymentName)

		ginkgo.By("checking the clusterrolebinding exists")
		err = client.Get(ctx, deploymentName, "", &rbacv1.ClusterRoleBinding{})
		Expect(err).ShouldNot(HaveOccurred(), "clusterrolebinding %s not found", deploymentName)

		ginkgo.By("checking the deployment is available")
		Eventually(ctx, func(ctx context.Context) (bool, error) {
			var dep appsv1.Deployment
			if err := client.Get(ctx, deploymentName, namespace, &dep); err != nil {
				return false, err
			}
			for _, cond := range dep.Status.Conditions {
				if cond.Type == appsv1.DeploymentAvailable && cond.Status == corev1.ConditionTrue {
					return true, nil
				}
			}
			return false, nil
		}).Should(BeTrue(), "deployment %s/%s should be available", namespace, deploymentName)
	})

	ginkgo.It("reconciles subjectpermissions", func(ctx context.Context) {
		spName := "dedicated-admins-e2e"
		subjectName := "dedicated-admins-e2e"
		testNamespaceName := "test-subjectpermissions"
		ginkgo.By("Working in test namespace " + testNamespaceName)
		// Clean up any leftover namespace from a previous run
		existing := &corev1.Namespace{}
		if err := client.Get(ctx, testNamespaceName, "", existing); err != nil {
			if !apierrors.IsNotFound(err) {
				ginkgo.Fail(fmt.Sprintf("Failed to check for existing test namespace: %v", err))
			}
			// namespace doesn't exist, nothing to clean up
		} else {
			// namespace exists, clean it up
			ginkgo.By("Cleaning up leftover test namespace " + testNamespaceName)
			if err := client.Delete(ctx, existing); err != nil && !apierrors.IsNotFound(err) {
				ginkgo.Fail(fmt.Sprintf("Failed to delete leftover test namespace: %v", err))
			}
			Eventually(func(g Gomega) {
				err := client.Get(ctx, testNamespaceName, "", &corev1.Namespace{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue(), fmt.Sprintf("unexpected error: %v", err))
			}).WithTimeout(2 * time.Minute).WithPolling(5 * time.Second).Should(Succeed())
		}

		// Create SubjectPermission test fixture
		ginkgo.By("Creating SubjectPermission test fixture " + spName)
		existingSP := &managedv1alpha1.SubjectPermission{}
		if err := client.Get(ctx, spName, namespace, existingSP); err != nil {
			if !apierrors.IsNotFound(err) {
				ginkgo.Fail(fmt.Sprintf("Failed to check for existing SubjectPermission: %v", err))
			}
		} else {
			ginkgo.By("Cleaning up leftover SubjectPermission " + spName)
			Expect(client.Delete(ctx, existingSP)).Should(Succeed(), "Failed to delete leftover SubjectPermission")
			Eventually(func(g Gomega) {
				err := client.Get(ctx, spName, namespace, &managedv1alpha1.SubjectPermission{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue(), fmt.Sprintf("unexpected error: %v", err))
			}).WithTimeout(30 * time.Second).WithPolling(2 * time.Second).Should(Succeed())
		}

		// Clean up stale RBAC resources from previous test runs that may
		// interfere with reconciliation expectations.
		ginkgo.By("Cleaning up any stale CRB and RoleBinding from previous runs")
		staleCRB := &rbacv1.ClusterRoleBinding{ObjectMeta: metav1.ObjectMeta{Name: "view-dedicated-admins-e2e"}}
		if err := client.Delete(ctx, staleCRB); err != nil && !apierrors.IsNotFound(err) {
			ginkgo.Fail(fmt.Sprintf("Failed to delete stale ClusterRoleBinding: %v", err))
		}
		Eventually(func(g Gomega) {
			err := client.Get(ctx, "view-dedicated-admins-e2e", "", &rbacv1.ClusterRoleBinding{})
			g.Expect(apierrors.IsNotFound(err)).To(BeTrue(), "stale ClusterRoleBinding still exists")
		}).WithTimeout(30 * time.Second).WithPolling(2 * time.Second).Should(Succeed())

		staleRB := &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: "edit-dedicated-admins-e2e", Namespace: testNamespaceName}}
		if err := client.Delete(ctx, staleRB); err != nil && !apierrors.IsNotFound(err) {
			ginkgo.Fail(fmt.Sprintf("Failed to delete stale RoleBinding: %v", err))
		}
		Eventually(func(g Gomega) {
			err := client.Get(ctx, "edit-dedicated-admins-e2e", testNamespaceName, &rbacv1.RoleBinding{})
			g.Expect(apierrors.IsNotFound(err)).To(BeTrue(), "stale RoleBinding still exists")
		}).WithTimeout(30 * time.Second).WithPolling(2 * time.Second).Should(Succeed())

		sp := &managedv1alpha1.SubjectPermission{
			ObjectMeta: metav1.ObjectMeta{
				Name:      spName,
				Namespace: namespace,
			},
			Spec: managedv1alpha1.SubjectPermissionSpec{
				SubjectKind: "Group",
				SubjectName: subjectName,
				ClusterPermissions: []string{
					"view",
				},
				Permissions: []managedv1alpha1.Permission{
					{
						ClusterRoleName:        "edit",
						NamespacesAllowedRegex: "^test-subjectpermissions$",
					},
				},
			},
		}
		ginkgo.By("Verifying operator deployment is ready and stable")
		Eventually(ctx, func(ctx context.Context) (bool, error) {
			var dep appsv1.Deployment
			if err := client.Get(ctx, deploymentName, namespace, &dep); err != nil {
				return false, err
			}
			for _, cond := range dep.Status.Conditions {
				if cond.Type == appsv1.DeploymentAvailable && cond.Status == corev1.ConditionTrue {
					return true, nil
				}
			}
			return false, nil
		}).Should(BeTrue(), "deployment %s/%s should be available", namespace, deploymentName)
		// Allow controller-runtime informer to complete initial list/watch sync.
		// The CI image deployment may have experienced ImagePullBackOff, leaving
		// the operator pod only seconds old at this point.
		time.Sleep(15 * time.Second)

		Expect(client.Create(ctx, sp)).Should(Succeed(), "Failed to create SubjectPermission test fixture")

		ginkgo.DeferCleanup(func(ctx context.Context) {
			ginkgo.By("Deleting SubjectPermission test fixture " + spName)
			Expect(client.Delete(ctx, sp)).Should(Succeed(), "Failed to delete SubjectPermission test fixture")
			ginkgo.By("Deleting ClusterRoleBinding view-dedicated-admins-e2e")
			if err := client.Delete(ctx, &rbacv1.ClusterRoleBinding{ObjectMeta: metav1.ObjectMeta{Name: "view-dedicated-admins-e2e"}}); err != nil && !apierrors.IsNotFound(err) {
				ginkgo.Fail(fmt.Sprintf("Failed to delete ClusterRoleBinding in cleanup: %v", err))
			}
			Eventually(func(g Gomega) {
				err := client.Get(ctx, "view-dedicated-admins-e2e", "", &rbacv1.ClusterRoleBinding{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue(), "ClusterRoleBinding still exists after cleanup")
			}).WithTimeout(30 * time.Second).WithPolling(2 * time.Second).Should(Succeed())
		})

		// Wait for the operator to reconcile the SubjectPermission.
		// After a delete+recreate cycle the operator's informer cache may take
		// time to sync the new object, especially on freshly installed PKO
		// ClusterPackage instances where the controller is still starting up.
		ginkgo.By("Waiting for SubjectPermission to be reconciled")
		Eventually(func(g Gomega) {
			var reconciled managedv1alpha1.SubjectPermission
			err := client.Get(ctx, spName, namespace, &reconciled)
			g.Expect(err).ShouldNot(HaveOccurred())
			if len(reconciled.Status.Conditions) == 0 {
				// Diagnostic: log operator pod status to aid debugging timeouts.
				var pods corev1.PodList
				if listErr := client.List(ctx, &pods, crclient.InNamespace(namespace)); listErr == nil {
					for i := range pods.Items {
						pod := &pods.Items[i]
						if !strings.HasPrefix(pod.Name, deploymentName) {
							continue
						}
						ready := false
						var restarts int32
						for _, cs := range pod.Status.ContainerStatuses {
							if cs.Ready {
								ready = true
							}
							restarts += cs.RestartCount
						}
						age := time.Since(pod.CreationTimestamp.Time).Truncate(time.Second)
						fmt.Fprintf(ginkgo.GinkgoWriter, "  pod %s: phase=%s ready=%t restarts=%d age=%s\n",
							pod.Name, pod.Status.Phase, ready, restarts, age)
					}
				}
			}
			g.Expect(reconciled.Status.Conditions).NotTo(BeEmpty(), "SubjectPermission has no status conditions yet")
		}).WithTimeout(5 * time.Minute).WithPolling(10 * time.Second).Should(Succeed())

		testNamespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: testNamespaceName}}

		// Register cleanup before Create so it runs even if creation fails
		ginkgo.DeferCleanup(func(ctx context.Context) {
			ginkgo.By("Deleting test namespace " + testNamespaceName)
			if err := client.Delete(ctx, testNamespace); err != nil && !apierrors.IsNotFound(err) {
				ginkgo.Fail(fmt.Sprintf("Failed to delete test namespace: %v", err))
			}
		})

		// Create test namespace, retrying in case the stale namespace is still terminating
		Eventually(ctx, func(ctx context.Context) error {
			testNamespace = &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: testNamespaceName}}
			return client.Create(ctx, testNamespace)
		}).WithTimeout(60*time.Second).WithPolling(2*time.Second).WithContext(ctx).Should(Succeed(), "Unable to create test namespace")

		clusterRoles, clusterRoleBindings, roleBindings := getSubjectPermissionRBACInfo(ctx, client, namespace, spName)

		var allClusterRoles rbacv1.ClusterRoleList
		err := client.List(ctx, &allClusterRoles)
		Expect(err).ShouldNot(HaveOccurred(), "failed to list clusterroles")
		ginkgo.By("Checking cluterroles in " + testNamespaceName)
		for _, clusterRoleName := range clusterRoles {
			found := false
			for i := range allClusterRoles.Items {
				if strings.HasPrefix(allClusterRoles.Items[i].Name, clusterRoleName) {
					found = true
					break
				}
			}
			Expect(found).To(BeTrue(), "subjectpermission clusterrole - "+clusterRoleName+" was not found for "+spName)
		}

		var allClusterRoleBindings rbacv1.ClusterRoleBindingList
		err = client.List(ctx, &allClusterRoleBindings)
		Expect(err).ShouldNot(HaveOccurred(), "failed to list clusterrolebindings")
		ginkgo.By("Checking cluterrolebindings in " + testNamespaceName)
		for _, clusterRoleBindingName := range clusterRoleBindings {
			found := false
			for i := range allClusterRoleBindings.Items {
				if strings.HasPrefix(allClusterRoleBindings.Items[i].Name, clusterRoleBindingName) {
					found = true
					break
				}
			}
			Expect(found).To(BeTrue(), "subjectpermissions clusterrolebinding - "+clusterRoleBindingName+" was not found for "+spName)
		}

		ginkgo.By("Checking rolebindings in " + testNamespaceName)
		for _, roleBindingName := range roleBindings {
			// rolebinding is observed to take a bit more time to create especially if the operator has just been upgraded
			Eventually(ctx, func(ctx context.Context) (bool, error) {
				var allRoleBindings rbacv1.RoleBindingList
				err = client.List(ctx, &allRoleBindings, crclient.InNamespace(testNamespaceName))
				for _, nsRoleBinding := range allRoleBindings.Items {
					if strings.HasPrefix(nsRoleBinding.Name, roleBindingName) {
						return true, nil
					}
				}
				return false, err
			}).WithTimeout(120*time.Second).WithPolling(2*time.Second).WithContext(ctx).Should(BeTrue(),
				"subjectpermissions rolebinding - "+roleBindingName+" was not found for "+spName)
		}

		// The fixture uses a test-only name and subject, so the production
		// SubjectPermission must survive the run.
		ginkgo.By("Verifying the production SubjectPermission dedicated-admins still exists")
		var prodSP managedv1alpha1.SubjectPermission
		Expect(client.Get(ctx, "dedicated-admins", namespace, &prodSP)).Should(Succeed(),
			"production SubjectPermission dedicated-admins is missing after the test run")

	})
})

func getSubjectPermissionRBACInfo(ctx context.Context, client *E2EClient, namespace string, spName string) ([]string, []string, []string) {
	var us managedv1alpha1.SubjectPermission
	err := client.Get(ctx, spName, namespace, &us)
	Expect(err).ShouldNot(HaveOccurred(), "unable to get subjectpermission")

	clusterRoles := us.Spec.ClusterPermissions

	clusterRoleBindings := []string{}
	for _, crName := range clusterRoles {
		clusterRoleBindings = append(clusterRoleBindings, crName+"-"+us.Name)
	}

	roleBindings := []string{}
	for _, perm := range us.Spec.Permissions {
		clusterRoles = append(clusterRoles, perm.ClusterRoleName)
		roleBindings = append(roleBindings, perm.ClusterRoleName+"-"+us.Name)
	}
	return clusterRoles, clusterRoleBindings, roleBindings
}
