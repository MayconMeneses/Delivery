package api

import (
	"testing"

	"github.com/pb33f/libopenapi"
	"github.com/pb33f/libopenapi-validator/schema_validation"
)

// O contrato precisa ser um documento OpenAPI 3.1 válido e com todas as referências resolvidas.
func TestOpenAPIDocumentIsValid(t *testing.T) {
	doc, err := libopenapi.NewDocument(OpenAPI)
	if err != nil {
		t.Fatalf("documento não carrega: %v", err)
	}
	if v := doc.GetVersion(); v != "3.1.0" {
		t.Fatalf("versão esperada 3.1.0, veio %s", v)
	}
	ok, errs := schema_validation.ValidateOpenAPIDocument(doc)
	for _, e := range errs {
		t.Errorf("meta-schema: %s (%s)", e.Message, e.Reason)
		for _, sv := range e.SchemaValidationErrors {
			t.Errorf("  em %s (linha %d): %s", sv.FieldPath, sv.Line, sv.Reason)
		}
	}
	if !ok {
		t.FailNow()
	}
	if _, err := doc.BuildV3Model(); err != nil {
		t.Fatalf("modelo não monta (referência quebrada?): %v", err)
	}
}

// Controle negativo: o mesmo verificador recusa um documento quebrado.
func TestOpenAPIValidatorRejectsBrokenDocument(t *testing.T) {
	broken := []byte("openapi: 3.1.0\ninfo:\n  version: 1\npaths:\n  /x:\n    get:\n      responses:\n        \"200\": { description: 7 }\n")
	doc, err := libopenapi.NewDocument(broken)
	if err != nil {
		return // recusado já na leitura
	}
	if ok, _ := schema_validation.ValidateOpenAPIDocument(doc); ok {
		t.Fatal("documento sem info.title e com tipos errados foi aceito")
	}
}
