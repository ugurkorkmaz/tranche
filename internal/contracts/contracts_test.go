package contracts_test

import (
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	_ "github.com/ugurkorkmaz/tranche/internal/contracts/collateral/v1"
	_ "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	_ "github.com/ugurkorkmaz/tranche/internal/contracts/ledger/v1"
	_ "github.com/ugurkorkmaz/tranche/internal/contracts/liquidity/v1"
	_ "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	_ "github.com/ugurkorkmaz/tranche/internal/contracts/pool/v1"
	_ "github.com/ugurkorkmaz/tranche/internal/contracts/runtime/v1"
)

func TestProtoContracts(t *testing.T) {
	var services, mutations, queries int
	var evalFound bool

	protoregistry.GlobalFiles.RangeFiles(func(file protoreflect.FileDescriptor) bool {
		if !strings.HasPrefix(string(file.Package()), "tranche.") {
			return true
		}

		fileServices := file.Services()
		for i := 0; i < fileServices.Len(); i++ {
			service := fileServices.Get(i)
			services++
			if !strings.HasSuffix(string(service.Name()), "Service") {
				t.Errorf("service %s must end with Service", service.FullName())
			}

			methods := service.Methods()
			for j := 0; j < methods.Len(); j++ {
				method := methods.Get(j)
				httpMethod, ok := methodHTTPMethod(method)
				if !ok {
					t.Errorf("method %s has no google.api.http rule", method.FullName())
					continue
				}

				if httpMethod == "GET" {
					queries++
					continue
				}

				mutations++
				field := method.Input().Fields().ByName("idempotency_key")
				if field == nil {
					t.Errorf("mutation %s request %s has no idempotency_key field",
						method.FullName(), method.Input().FullName())
					continue
				}
				if field.Kind() != protoreflect.StringKind || field.IsList() || field.IsMap() {
					t.Errorf("mutation %s idempotency_key must be a singular string", method.FullName())
				}

				if method.FullName() == "tranche.policy.v1.PolicyService.Eval" {
					evalFound = true
					checkEvalContract(t, method)
				}
			}
		}
		return true
	})

	if services == 0 || mutations == 0 || queries == 0 {
		t.Fatalf("contract counts = services %d mutations %d queries %d, want all non-zero",
			services, mutations, queries)
	}
	if !evalFound {
		t.Fatal("tranche.policy.v1.PolicyService.Eval was not found")
	}
}

func TestPolicyExpressionIsTransportOnly(t *testing.T) {
	for _, name := range []string{
		"tranche.policy.v1.PolicyVersion",
		"tranche.policy.v1.CreatePolicyVersionRequest",
	} {
		descriptor, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(name))
		if err != nil {
			t.Fatalf("find %s: %v", name, err)
		}
		message, ok := descriptor.(protoreflect.MessageDescriptor)
		if !ok {
			t.Fatalf("%s is not a message", name)
		}
		field := message.Fields().ByName("expression")
		if field == nil || field.Kind() != protoreflect.StringKind {
			t.Errorf("%s must have a string expression field for stored CEL text", name)
		}
	}
}

func TestCommonErrorContract(t *testing.T) {
	descriptor, err := protoregistry.GlobalFiles.FindDescriptorByName("tranche.common.v1.Error")
	if err != nil {
		t.Fatalf("find Error message: %v", err)
	}
	message, ok := descriptor.(protoreflect.MessageDescriptor)
	if !ok {
		t.Fatalf("tranche.common.v1.Error is not a message")
	}
	for _, fieldName := range []string{
		"code", "message", "reason_code", "field_violations", "request_id", "idempotency_key",
	} {
		if message.Fields().ByName(protoreflect.Name(fieldName)) == nil {
			t.Errorf("Error message has no %s field", fieldName)
		}
	}

	enumDescriptor, err := protoregistry.GlobalFiles.FindDescriptorByName("tranche.common.v1.ReasonCode")
	if err != nil {
		t.Fatalf("find ReasonCode enum: %v", err)
	}
	enum, ok := enumDescriptor.(protoreflect.EnumDescriptor)
	if !ok {
		t.Fatalf("tranche.common.v1.ReasonCode is not an enum")
	}
	for _, valueName := range []string{
		"REASON_CODE_UNSPECIFIED",
		"REASON_CODE_POLICY_REJECTED",
		"REASON_CODE_FUNDED_BY_HYBRID_BRIDGE",
	} {
		if enum.Values().ByName(protoreflect.Name(valueName)) == nil {
			t.Errorf("ReasonCode enum has no %s value", valueName)
		}
	}
}

func checkEvalContract(t *testing.T, method protoreflect.MethodDescriptor) {
	t.Helper()

	if method.Input().Name() != "EvalRequest" || method.Output().Name() != "EvalResponse" {
		t.Errorf("Eval types = %s/%s, want EvalRequest/EvalResponse",
			method.Input().Name(), method.Output().Name())
	}
	for _, fieldName := range []string{
		"idempotency_key", "policy_key", "version", "input_schema_version", "context",
	} {
		if method.Input().Fields().ByName(protoreflect.Name(fieldName)) == nil {
			t.Errorf("EvalRequest has no %s field", fieldName)
		}
	}
	for _, fieldName := range []string{
		"policy_key", "version", "result", "reason_code", "input_digest", "trace_id", "policy_version",
	} {
		if method.Output().Fields().ByName(protoreflect.Name(fieldName)) == nil {
			t.Errorf("EvalResponse has no %s field", fieldName)
		}
	}
}

func methodHTTPMethod(method protoreflect.MethodDescriptor) (string, bool) {
	options := method.Options()
	if options == nil {
		return "", false
	}
	extension := proto.GetExtension(options, annotations.E_Http)
	rule, ok := extension.(*annotations.HttpRule)
	if !ok || rule == nil {
		return "", false
	}
	switch {
	case rule.GetGet() != "":
		return "GET", true
	case rule.GetPost() != "":
		return "POST", true
	case rule.GetPut() != "":
		return "PUT", true
	case rule.GetPatch() != "":
		return "PATCH", true
	case rule.GetDelete() != "":
		return "DELETE", true
	default:
		return "", false
	}
}
