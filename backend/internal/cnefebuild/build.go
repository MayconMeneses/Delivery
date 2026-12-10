// Package cnefebuild agrega o CSV do CNEFE (um endereço por linha) em ruas e
// localidades. Só o agregado sai daqui: números, complementos e coordenadas de casas
// são descartados, e lugares com poucos endereços não ganham coordenada.
package cnefebuild

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/delivery/backend/internal/lai"
)

const (
	// minAddresses: abaixo disso o lugar não ganha coordenada (apontaria para casas).
	minAddresses = 5
	// Espalhamento máximo (90% dos endereços) para um ponto único ser útil.
	streetSpreadM   = 800
	localitySpreadM = 1500
)

// Tipos que são logradouro. "SITIO", "ALTO" e "LOTEAMENTO" são lugares, não ruas.
var streetTypes = map[string]bool{"RUA": true, "AVENIDA": true, "TRAVESSA": true, "BECO": true,
	"PRACA": true, "RODOVIA": true, "ESTRADA": true, "ENTRADA": true}
var placeTypes = map[string]string{"SITIO": "rural_locality", "ALTO": "community", "LOTEAMENTO": "community"}

// O CNEFE vem sem acento. Só entram palavras de grafia certa; as demais ficam como estão.
var accents = map[string]string{"sao": "são", "jose": "josé", "joao": "joão", "antonio": "antônio",
	"conceicao": "conceição", "praca": "praça", "sitio": "sítio", "tres": "três", "betania": "betânia",
	"reparticao": "repartição", "croata": "croatá", "america": "américa", "cicero": "cícero",
	"dionisia": "dionísia", "espirito": "espírito", "goncalo": "gonçalo", "goncalves": "gonçalves",
	"colegio": "colégio", "inacio": "inácio", "coracao": "coração", "satiro": "sátiro", "fatima": "fátima",
	"irmaos": "irmãos", "militao": "militão", "lucio": "lúcio", "canaa": "canaã", "caicara": "caiçara",
	"caninde": "canindé", "agua": "água", "eugenio": "eugênio", "amalia": "amália", "andre": "andré",
	"picarra": "piçarra", "ambrosio": "ambrósio", "simao": "simão"}

// Erros de digitação evidentes do próprio arquivo.
var typos = map[string]string{"d0": "do", "saoroque": "sao roque", "repaticao": "reparticao", "coata": "croata",
	"canpestre": "campestre", "caninder": "caninde", "dguinha": "daguinha"}

var lowerWords = map[string]bool{"de": true, "da": true, "do": true, "das": true, "dos": true, "e": true, "a": true, "o": true, "para": true}
var spaces = regexp.MustCompile(`\s+`)

func tidy(s string) string {
	words := strings.Fields(strings.ToLower(s))
	for i, w := range words {
		if t, ok := typos[w]; ok {
			words[i] = t
		}
	}
	out := words[:0]
	for _, w := range strings.Fields(strings.Join(words, " ")) {
		if len(out) > 0 && out[len(out)-1] == w { // "SITIO SITIO CAMPOS"
			continue
		}
		out = append(out, w)
	}
	return strings.Join(out, " ")
}

func display(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		if i > 0 && lowerWords[w] {
			continue
		}
		if a, ok := accents[w]; ok {
			w = a
		}
		r := []rune(w)
		words[i] = strings.ToUpper(string(r[:1])) + string(r[1:])
	}
	return strings.Join(words, " ")
}

// plain compara nomes: minúsculas, sem acento e sem diferença entre s e z.
func plain(s string) string {
	s = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o",
		"õ", "o", "ú", "u", "ç", "c", "z", "s").Replace(strings.ToLower(s))
	return spaces.ReplaceAllString(strings.TrimSpace(s), " ")
}

type group struct {
	lat, lng []float64
	ceps     map[string]int
	n        int
}

func (g *group) add(lat, lng float64, cep string) {
	g.n++
	if g.ceps == nil {
		g.ceps = map[string]int{}
	}
	g.ceps[cep]++
	if lat != 0 && lng != 0 {
		g.lat, g.lng = append(g.lat, lat), append(g.lng, lng)
	}
}

func median(v []float64) float64 {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	return s[len(s)/2]
}

// center devolve o ponto mediano arredondado (~100 m), ou nil se seria enganoso ou identificaria casas.
func (g *group) center(maxSpreadM float64) (*float64, *float64) {
	if len(g.lat) < minAddresses {
		return nil, nil
	}
	la, ln := median(g.lat), median(g.lng)
	d := make([]float64, len(g.lat))
	for i := range d {
		d[i] = 111195 * math.Hypot(g.lat[i]-la, (g.lng[i]-ln)*math.Cos(la*math.Pi/180))
	}
	sort.Float64s(d)
	if d[len(d)*9/10] > maxSpreadM {
		return nil, nil
	}
	la, ln = math.Round(la*1000)/1000, math.Round(ln*1000)/1000
	return &la, &ln
}

func (g *group) cep() string {
	best := ""
	for c, n := range g.ceps {
		if best == "" || n > g.ceps[best] || (n == g.ceps[best] && c < best) {
			best = c
		}
	}
	if len(best) == 8 {
		return best[:5] + "-" + best[5:]
	}
	return ""
}

// Build lê o CSV de um município e devolve só o agregado.
func Build(r io.Reader, ibge lai.IBGEMunicipality) (lai.CNEFEMunicipality, error) {
	out := lai.CNEFEMunicipality{IBGEID: ibge.Municipality.IBGEID}
	c := csv.NewReader(r)
	c.Comma, c.LazyQuotes = ';', true
	head, err := c.Read()
	if err != nil {
		return out, err
	}
	col := map[string]int{}
	for i, h := range head {
		col[h] = i
	}
	for _, k := range []string{"COD_MUNICIPIO", "COD_DISTRITO", "CEP", "DSC_LOCALIDADE", "NOM_TIPO_SEGLOGR", "NOM_TITULO_SEGLOGR", "NOM_SEGLOGR", "LATITUDE", "LONGITUDE"} {
		if _, ok := col[k]; !ok {
			return out, fmt.Errorf("coluna %s ausente", k)
		}
	}
	districts := map[string]string{} // nome comparável -> código IBGE
	for _, d := range ibge.Districts {
		districts[plain(d.Name)] = d.IBGEID
	}

	type key struct{ street, place, dist string }
	streets := map[key]*group{}
	places := map[string]*group{} // localidades da coluna DSC_LOCALIDADE
	sites := map[string]*group{}  // "SITIO X" etc. na coluna de logradouro
	siteKind := map[string]string{}
	for {
		rec, err := c.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, err
		}
		f := func(k string) string { return strings.TrimSpace(rec[col[k]]) }
		if f("COD_MUNICIPIO") != out.IBGEID {
			return out, fmt.Errorf("linha de outro município: %s", f("COD_MUNICIPIO"))
		}
		lat, _ := strconv.ParseFloat(f("LATITUDE"), 64)
		lng, _ := strconv.ParseFloat(f("LONGITUDE"), 64)
		place := tidy(f("DSC_LOCALIDADE"))
		if place != "" {
			if places[place] == nil {
				places[place] = &group{}
			}
			places[place].add(lat, lng, f("CEP"))
		}
		typ := f("NOM_TIPO_SEGLOGR")
		name := tidy(typ + " " + f("NOM_TITULO_SEGLOGR") + " " + f("NOM_SEGLOGR"))
		if strings.Contains(name, "sem denominacao") || len(strings.Fields(name)) < 2 {
			continue
		}
		if kind, ok := placeTypes[typ]; ok {
			if sites[name] == nil {
				sites[name] = &group{}
			}
			sites[name].add(lat, lng, f("CEP"))
			siteKind[name] = kind
		} else if streetTypes[typ] && place != "" {
			k := key{name, place, f("COD_DISTRITO")}
			if streets[k] == nil {
				streets[k] = &group{}
			}
			streets[k].add(lat, lng, f("CEP"))
		}
	}

	// Localidades: ficam fora as que repetem um distrito oficial e as muito pequenas.
	seen := map[string]bool{}
	for d := range districts {
		seen[d] = true
	}
	bare := func(n string) string { return strings.TrimPrefix(plain(n), "sitio ") }
	addPlace := func(name, kind string, g *group) {
		if g.n < minAddresses || seen[bare(name)] {
			return
		}
		seen[bare(name)] = true
		la, ln := g.center(localitySpreadM)
		out.Localities = append(out.Localities, lai.CNEFELocality{Name: display(name), Kind: kind, Lat: la, Lng: ln})
	}
	for _, n := range sortedKeys(places) {
		kind := "community"
		if strings.HasPrefix(n, "sitio ") {
			kind = "rural_locality"
		}
		addPlace(n, kind, places[n])
	}
	for _, n := range sortedKeys(sites) {
		addPlace(n, siteKind[n], sites[n])
	}
	byBare := map[string]string{}
	for _, l := range out.Localities {
		byBare[bare(l.Name)] = l.Name
	}

	// Ruas: uma linha por (rua, bairro). O bairro que não virou localidade cai no distrito oficial.
	type target struct{ street, district, locality string }
	merged := map[target]*group{}
	for k, g := range streets {
		t := target{street: k.street}
		if id, ok := districts[bare(k.place)]; ok {
			t.district = id
		} else if l, ok := byBare[bare(k.place)]; ok {
			t.locality = l
		} else {
			t.district = k.dist
		}
		m := merged[t]
		if m == nil {
			m = &group{ceps: map[string]int{}}
			merged[t] = m
		}
		m.n += g.n
		m.lat, m.lng = append(m.lat, g.lat...), append(m.lng, g.lng...)
		for c, n := range g.ceps {
			m.ceps[c] += n
		}
	}
	// Sobras de poucos endereços da mesma rua em bairro vizinho são ruído de coleta.
	biggest := map[string]int{}
	for t, g := range merged {
		biggest[t.street] = max(biggest[t.street], g.n)
	}
	for t, g := range merged {
		if g.n < minAddresses && g.n < biggest[t.street] {
			continue
		}
		la, ln := g.center(streetSpreadM)
		out.Streets = append(out.Streets, lai.CNEFEStreet{Name: display(t.street), PostalCode: g.cep(),
			District: t.district, Locality: t.locality, Lat: la, Lng: ln})
	}
	sort.Slice(out.Streets, func(i, j int) bool {
		a, b := out.Streets[i], out.Streets[j]
		return a.Name+"|"+a.Locality+"|"+a.District < b.Name+"|"+b.Locality+"|"+b.District
	})
	return out, nil
}

func sortedKeys(m map[string]*group) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
