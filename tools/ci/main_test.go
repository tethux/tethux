package main

import (
	"slices"
	"strings"
	"testing"

	ciframework "github.com/tethux/tethux/internal/ci"
)

func TestLaptopWorkflowRunsContainerIntegration(t *testing.T) {
	workflow, err := workflowFor("laptop", t.TempDir(), "docker", "all", "test-run")
	if err != nil {
		t.Fatal(err)
	}

	wanted := map[string]bool{
		"build-cli":         false,
		"bridge":            false,
		"provider":          false,
		"topology":          false,
		"libvirt-network":   false,
		"dynamips-topology": false,
		"provider-matrix":   false,
	}
	for _, step := range workflow.Steps {
		if _, ok := wanted[step.Name]; ok {
			wanted[step.Name] = true
		}
	}
	for name, found := range wanted {
		if !found {
			t.Errorf("laptop workflow is missing host integration step %q", name)
		}
	}
	matrix := workflowStep(t, &workflow, "provider-matrix")
	if !slices.Equal(matrix.DependsOn, []string{"build-cli"}) || matrix.Privilege != ciframework.PrivilegeRoot {
		t.Fatalf("mixed graph needs the CLI and root: %#v", matrix)
	}
	bridge := workflowStep(t, &workflow, "bridge")
	if len(bridge.DependsOn) != 1 || bridge.DependsOn[0] != "build-cli" {
		t.Fatalf("bridge step does not depend on the CLI build: %#v", bridge.DependsOn)
	}
	topology := workflowStep(t, &workflow, "topology")
	if !slices.Contains(topology.Args, "all") {
		t.Fatalf("Docker laptop must test topologies on all providers: %#v", topology.Args)
	}
	if !slices.Contains(topology.Args, "--interface-timeout") || !slices.Contains(topology.Args, "45s") {
		t.Fatalf("topology step lacks the host startup allowance: %#v", topology.Args)
	}
}

func TestBridgeWorkflowBuildsCLIForConformanceTest(t *testing.T) {
	workflow, err := workflowFor("bridge", t.TempDir(), "", "", "test-run")
	if err != nil {
		t.Fatal(err)
	}

	build := workflowStep(t, &workflow, "build-cli")
	bridge := workflowStep(t, &workflow, "bridge")
	if len(bridge.DependsOn) != 1 || bridge.DependsOn[0] != build.Name {
		t.Fatalf("bridge dependencies = %#v, want build-cli", bridge.DependsOn)
	}
	if !slices.Contains(bridge.Args, "--tethux") {
		t.Fatalf("bridge arguments do not provide the CLI binary: %#v", bridge.Args)
	}
}

func TestRepositoryCheckIsOneDeclarativeWorkflow(t *testing.T) {
	workflow, err := repositoryWorkflow(tethuxRoot(t), "check")
	if err != nil {
		t.Fatal(err)
	}
	if err := ciframework.ValidateWorkflow(workflow); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"goimports-check", "repolint-architecture", "go-lint", "go-test", "build-tethux", "build-runtime", "build-ci", "proto-format", "proto-lint", "runtime-integration", "runtime-topology"} {
		step := workflowStep(t, &workflow, name)
		if step.Command == "mise" || step.Timeout == 0 {
			t.Fatalf("step %q is not a complete command declaration: %+v", name, step)
		}
	}
	runtimeStep := workflowStep(t, &workflow, "runtime-integration")
	if !slices.Contains(runtimeStep.Args, "-race") || !slices.Contains(runtimeStep.Args, "./runtime") {
		t.Fatalf("runtime integration must exercise the race detector: %#v", runtimeStep)
	}
	topologyStep := workflowStep(t, &workflow, "runtime-topology")
	if !slices.Contains(topologyStep.Args, "--tethux") || !slices.Equal(topologyStep.DependsOn, []string{"runtime-integration"}) {
		t.Fatalf("runtime topology must exercise the built CLI: %#v", topologyStep)
	}
	architecture := workflowStep(t, &workflow, "repolint-architecture")
	if architecture.Command != "go" || !slices.Contains(architecture.Args, "--require-rules="+requiredArchitectureRules) || !slices.Contains(architecture.Args, ".repolint-architecture.toml") {
		t.Fatalf("architecture policies are not enforced by the pinned tool: %#v", architecture)
	}
	if !slices.Equal(workflowStep(t, &workflow, "go-lint").DependsOn, []string{"repolint-architecture"}) {
		t.Fatal("golangci-lint must depend on architecture policy checks")
	}
	if !workflowStep(t, &workflow, "goimports-check").RequireEmptyStdout {
		t.Fatal("goimports check does not declare its stdout contract")
	}
}

func tethuxRoot(t *testing.T) string {
	t.Helper()
	root, err := ciframework.RepositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestResolveRunIDCanonicalizesBeforeWorkflowConstruction(t *testing.T) {
	runID, err := resolveRunID("019FE7E4-DAF2-7D54-9F77-980BC8619FCA")
	if err != nil {
		t.Fatal(err)
	}
	if runID != "019fe7e4-daf2-7d54-9f77-980bc8619fca" {
		t.Fatalf("run ID was not canonicalized: %q", runID)
	}

	generated, err := resolveRunID("")
	if err != nil {
		t.Fatal(err)
	}
	if len(generated) != 36 || generated[14] != '7' {
		t.Fatalf("generated run ID is not UUIDv7: %q", generated)
	}
}

func TestRemoteLaptopExplicitlyMarksNonInteractiveCIRunner(t *testing.T) {
	args := remoteLaptopArgs("/tmp/tethux-ci-deadbeef", "docker", "laptop-100")
	joined := strings.Join(args, " ")
	for _, expected := range []string{
		"env -C /tmp/tethux-ci-deadbeef",
		"-c env TETHUX_CI_RUNNER=1 go run ./tools/ci run laptop",
		"--runtime docker",
		"--device laptop-100",
	} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("remote command %q does not contain %q", joined, expected)
		}
	}
}

func workflowStep(t *testing.T, workflow *ciframework.Workflow, name string) *ciframework.Step {
	t.Helper()
	for index := range workflow.Steps {
		if workflow.Steps[index].Name == name {
			return &workflow.Steps[index]
		}
	}
	t.Fatalf("workflow is missing step %q", name)
	return nil
}
