package paper

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

func example() *sdk.Document {
	list := sdk.Checklist{Name: "Revisão", Items: []sdk.ChecklistItem{
		{Text: "Conferir preços", By: "Ana Lima"}, {Text: "Testar no celular", About: "Em Android e iPhone."},
	}}
	doc := &sdk.Document{Title: "Site da Padaria São João 🍞", Code: "PRJ-2026-0001", Parts: []sdk.DocumentPart{
		{Facts: []sdk.DocumentFact{{Name: "Cliente", Value: "Padaria São João"}, {Name: "Situação", Value: "Em andamento"},
			{Name: "Equipe", Value: strings.Repeat("Ana Lima, ", 20)}, {Name: "Tags", Value: "Nenhuma"}}},
		{Title: "Descrição", Rich: `<h2>Objetivo</h2><p>Vender <strong>mais <em>pães</em></strong> por <a href="https://example.com">delivery</a>, com <span data-ink="#ffff00">cor clara</span> e <span data-size="24" data-font="georgia">letra grande</span>.</p>` +
			`<ul><li><p>Um</p><ol><li><p>Dentro</p></li></ol></li><li><p>Dois ` + strings.Repeat("palavras ", 40) + `</p></li></ul><blockquote><p>Citação<br>em duas linhas</p></blockquote><p>Fim {pages} ✓ ЖΩ 日本</p>`},
		{Title: "Checklist do projeto", Checklists: []sdk.Checklist{list}},
	}}
	tasks := sdk.DocumentPart{Title: "Tarefas"}
	for range 40 {
		tasks.Entries = append(tasks.Entries, sdk.DocumentEntry{Title: "Criar a página inicial", Detail: "Em andamento · Ana Lima · 05/01/2027", Checklists: []sdk.Checklist{list}})
	}
	doc.Parts = append(doc.Parts, tasks, sdk.DocumentPart{Title: "Valores", Note: "Sem valor fiscal.", Lines: []sdk.DocumentLine{
		{Name: strings.Repeat("Redes sociais ", 20), Value: "R$ 2.500,00"}, {Name: "Total", Value: "R$ 2.500,00", Strong: true},
	}})

	return doc
}

func TestDrawMakesTheSamePDF(t *testing.T) {
	sheet := Sheet{Agency: "Agência Exemplo", Date: "24/12/2026", Page: "Página {page} de {pages}", Lang: "pt-BR", Made: time.Unix(0, 0).UTC()}
	file, err := Draw(example(), sheet)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(file, []byte("%PDF-")) || bytes.Count(file, []byte("/Type /Page\n")) < 4 {
		t.Errorf("got %d bytes that start with %q", len(file), file[:min(8, len(file))])
	}
	if again, err := Draw(example(), sheet); err != nil || !bytes.Equal(file, again) {
		t.Errorf("the same document makes another file: %v", err)
	}
	if path := os.Getenv("PAPER_EXAMPLE"); path != "" { // To look at it.
		if err := os.WriteFile(path, file, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInkStaysReadableOnPaper(t *testing.T) {
	if r, g, b := ink("#1d4ed8"); r != 0x1d || g != 0x4e || b != 0xd8 {
		t.Errorf("a dark color became %d, %d, %d", r, g, b)
	}
	if r, g, b := ink("#ffffff"); r > 140 || g > 140 || b > 140 {
		t.Errorf("white stayed %d, %d, %d", r, g, b)
	}
}
