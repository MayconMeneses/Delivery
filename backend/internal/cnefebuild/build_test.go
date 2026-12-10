package cnefebuild

import (
	"fmt"
	"strings"
	"testing"

	"github.com/delivery/backend/internal/lai"
)

const header = "COD_MUNICIPIO;COD_DISTRITO;CEP;DSC_LOCALIDADE;NOM_TIPO_SEGLOGR;NOM_TITULO_SEGLOGR;NOM_SEGLOGR;NUM_ENDERECO;LATITUDE;LONGITUDE\n"

func row(n int, loc, typ, title, name string, lat, lng float64) string {
	return strings.Repeat(fmt.Sprintf("1;105;62390000;%s;%s;%s;%s;123;%f;%f\n", loc, typ, title, name, lat, lng), n)
}

func build(t *testing.T, body string) (lai.CNEFEMunicipality, error) {
	t.Helper()
	m := lai.IBGEMunicipality{State: "CE"}
	m.Municipality.IBGEID = "1"
	m.Districts = append(m.Districts, struct {
		IBGEID string `json:"ibge_id"`
		Name   string `json:"name"`
	}{"105", "Santa Tereza"})
	return Build(strings.NewReader(header+body), m)
}

func TestBuildAggregates(t *testing.T) {
	out, err := build(t,
		row(6, "CENTRO", "RUA", "SAO", "JOSE", -4.41234, -40.91234)+
			row(2, "SANTA TERESA", "RUA", "SAO", "JOSE", -4.4, -40.9)+ // sobra em outro bairro
			row(2, "SANTA TERESA", "TRAVESSA", "", "BORIS", -4.4, -40.9)+ // poucos endereços
			row(9, "CENTRO", "RUA", "", "SEM DENOMINACAO 4", -4.4, -40.9)+
			row(6, "CENTRO", "SITIO", "", "SITIO CAMPOS", -4.4, -40.9)+
			row(6, "CENTRO", "SITIO", "", "SANTA TERESA", -4.4, -40.9)+ // repete o distrito
			row(3, "CENTRO", "ESTRADA", "", "LONGA", -4.40, -40.9)+row(3, "CENTRO", "ESTRADA", "", "LONGA", -4.45, -40.9))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]lai.CNEFEStreet{}
	for _, s := range out.Streets {
		got[s.Name] = s
	}
	if len(out.Streets) != 3 {
		t.Fatalf("esperava 3 ruas: %+v", out.Streets)
	}
	sj := got["Rua São José"]
	if sj.Locality != "Centro" || sj.PostalCode != "62390-000" || sj.Lat == nil || *sj.Lat != -4.412 || *sj.Lng != -40.912 {
		t.Errorf("rua errada (ou ponto não arredondado): %+v", sj)
	}
	if b := got["Travessa Boris"]; b.District != "105" || b.Lat != nil {
		t.Errorf("rua com poucos endereços não pode ter coordenada: %+v", b)
	}
	if got["Estrada Longa"].Lat != nil {
		t.Errorf("estrada espalhada não pode ter ponto único")
	}
	var names []string
	for _, l := range out.Localities {
		names = append(names, l.Name+":"+l.Kind)
	}
	if strings.Join(names, ",") != "Centro:community,Sítio Campos:rural_locality" {
		t.Errorf("localidades: %v", names)
	}
}

func TestBuildRejectsBadInput(t *testing.T) {
	if _, err := build(t, strings.Replace(row(1, "CENTRO", "RUA", "", "A B", 0, 0), "1;105", "2;105", 1)); err == nil {
		t.Error("linha de outro município deveria falhar")
	}
	if _, err := Build(strings.NewReader("A;B\n1;2\n"), lai.IBGEMunicipality{}); err == nil {
		t.Error("coluna ausente deveria falhar")
	}
}
