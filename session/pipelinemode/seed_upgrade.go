package pipelinemode

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/stagecfg"
)

// currentSDDSeedHash is the seed version: the hash of the shipped default. When the
// default changes, move this value into previousSDDSeedHashes and record the new one,
// otherwise installs holding the old text are treated as edited and never upgraded.
const currentSDDSeedHash = "23ffb4f68bde9cb63ddb2bb2059fe6759b56637c42ca53641fa99de9efe3a0bf"

// previousSDDSeedHashes are the hashes of every default shipped before the current one.
var previousSDDSeedHashes = []string{
	"af9d7bbb4af0045781d6e0ea43e72dfc870cdc347990d073b09e4c9f0e16e0b7", // 2026-07-24
	"cbbea706307d0fb0fb35fd7b967fc35b77e96f60b61965b3f0881004a24acd6a", // 2026-07-25
	"c3ab7180a8432f659430eb4dde95e17cd1b50a38346d36da87db7436e5dd7d67", // 2026-07-30
	"16c9556285ab4ff853418c63505a9427583920336e3485fcb08c6cbae9d423bb", // 2026-08-05
	"7e0d0b6b83761e428230de18e13c3dbb81fc775b026cbfdd3dd535c06633e6f2", // 2026-08-12
	"258e0be082b73416abf13081a24d7f4aeb52f2154269dd8444e343b67a21cefe", // 2026-08-19
	"3ad9649b0d80c29855a713a447f77d847381878190d9ef8863a391ef4c01f75b", // 2026-09-28
	"4636caca910e85970fa2515f2e8a26b286fc0173d19dd442e04fee579eb3c74d", // 2026-10-05
	"da7fab1e6b84d1bb8fa8803897fae6ec9c0ec4235666128669b5f6e3062dbadb", // 2026-10-05
	"56e96a7013f3a90481079ed28de30e442fa7b63f575140057a7a281898938705", // 2026-11-09
	"b91472023ab1928633de80aa163c732b9656ebc76baff172956d8552ec7fb02b", // 2026-11-09
	"62afe7fe25259645676ff181f4da2b3ba0a2c179ab7a56ab3c04704426463528", // 2026-11-19
	"aa89c204597dc0ce999dddf04b30c03f771094c38fffaa252e7e37e384c3a633", // 2026-12-31
}

// sddSeedHash covers the text a seed owns. Enabled and stage executors are operator
// settings: changing them neither blocks an upgrade nor is overwritten by one.
func sddSeedHash(name, description string, templates ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(append([]string{name, description}, templates...), "\x00")))
	return hex.EncodeToString(sum[:])
}

func inputSeedHash(in stagecfg.PipelineModeCreateInput) string {
	return sddSeedHash(in.Name, in.Description,
		in.StatusCommandTemplate, in.DoneCommandTemplate, in.FailCommandTemplate,
		in.ReviewCommandTemplate, in.ShipCommandTemplate, in.HelpCommandTemplate,
		in.TriagePromptTemplate, in.ReviewPromptTemplate, in.InitialPromptTemplate)
}

func rowSeedHash(m *ent.PipelineMode) string {
	return sddSeedHash(m.Name, m.Description,
		m.StatusCommandTemplate, m.DoneCommandTemplate, m.FailCommandTemplate,
		m.ReviewCommandTemplate, m.ShipCommandTemplate, m.HelpCommandTemplate,
		m.TriagePromptTemplate, m.ReviewPromptTemplate, m.InitialPromptTemplate)
}

func upgradeSDDPipelineMode(ctx context.Context, repo stagecfg.PipelineModeRepository, row *ent.PipelineMode, in stagecfg.PipelineModeCreateInput) error {
	have := rowSeedHash(row)
	if have == inputSeedHash(in) {
		return nil
	}
	if !slices.Contains(previousSDDSeedHashes, have) {
		log.WarningLog().Printf("[PipelineEngine] the %q pipeline mode differs from this version's default and matches no earlier one (edited, or written by a newer version), so it was left alone. To take this default, delete the mode in /settings/pipeline-modes and restart. Deleting also drops its enabled and stage executor settings.", row.Slug)
		return nil
	}
	if _, err := repo.Update(ctx, row.ID, stagecfg.PipelineModeUpdateInput{
		Name:                  &in.Name,
		Description:           &in.Description,
		StatusCommandTemplate: &in.StatusCommandTemplate,
		DoneCommandTemplate:   &in.DoneCommandTemplate,
		FailCommandTemplate:   &in.FailCommandTemplate,
		ReviewCommandTemplate: &in.ReviewCommandTemplate,
		ShipCommandTemplate:   &in.ShipCommandTemplate,
		HelpCommandTemplate:   &in.HelpCommandTemplate,
		TriagePromptTemplate:  &in.TriagePromptTemplate,
		ReviewPromptTemplate:  &in.ReviewPromptTemplate,
		InitialPromptTemplate: &in.InitialPromptTemplate,
	}); err != nil {
		return fmt.Errorf("EnsureDefaultSDDPipelineMode: Update: %w", err)
	}
	log.InfoLog().Printf("[PipelineEngine] upgraded the unedited %q pipeline mode to the current default", row.Slug)
	return nil
}
