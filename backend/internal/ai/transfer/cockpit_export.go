package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

// exportCockpitJSON 委托各平台 spi.CockpitExportCapable 输出第三方 Cockpit 兼容明文 JSON（零核心平台分支）。
func (s *Service) exportCockpitJSON(ctx context.Context, req spi.ExportRequest) (spi.ExportResult, error) {
	plat := strings.ToLower(strings.TrimSpace(req.Platform))
	if plat == "" {
		plat = "all"
	}
	idSet := make(map[string]struct{}, len(req.AccountIDs))
	for _, id := range req.AccountIDs {
		if t := strings.TrimSpace(id); t != "" {
			idSet[t] = struct{}{}
		}
	}
	stripPersonal := req.StripPersonalMeta || len(idSet) == 1

	var accounts []spi.StoredAccount
	var err error
	if plat == "all" {
		accounts, err = s.repo.ListAllAccounts(ctx)
	} else {
		accounts, err = s.repo.ListAccounts(ctx, plat)
	}
	if err != nil {
		return spi.ExportResult{}, err
	}

	byPlat, total := s.collectCockpitExportItems(accounts, idSet, stripPersonal)
	if total == 0 {
		return spi.ExportResult{}, errors.New(i18n.T("ai.transfer.cockpitEmptyExport"))
	}

	payload := s.buildCockpitExportPayload(ctx, plat, byPlat, stripPersonal)
	encoded, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return spi.ExportResult{}, err
	}
	res := spi.ExportResult{
		Mode:         "cockpit_json",
		Format:       "cockpit_json",
		AccountCount: total,
		Encrypted:    false,
	}
	if savePath := strings.TrimSpace(req.SavePath); savePath != "" {
		if err = persistence.AtomicWriteFile(savePath, append(encoded, '\n'), 0o600); err != nil {
			return spi.ExportResult{}, fmt.Errorf("%s", i18n.T("ai.transfer.writeCockpitExportErr", i18n.Vars{"err": err}))
		}
		res.SavedPath = savePath
	} else {
		res.Content = string(encoded)
	}
	return res, nil
}

func (s *Service) collectCockpitExportItems(accounts []spi.StoredAccount, idSet map[string]struct{}, stripPersonal bool) (map[string][]map[string]any, int) {
	byPlat := make(map[string][]map[string]any)
	total := 0
	for _, acc := range accounts {
		if len(idSet) > 0 {
			if _, ok := idSet[acc.ID]; !ok {
				continue
			}
		}
		plug, ok := s.host.Plugin(acc.Platform)
		if !ok {
			continue
		}
		var rawCreds json.RawMessage
		if acc.CredentialsSealed != "" {
			if plain := s.env.OpenSecret(acc.CredentialsSealed); plain != "" {
				rawCreds = json.RawMessage(plain)
			}
		}
		var item map[string]any
		if ce := spi.ResolveCapabilities(plug).Transfer.CockpitExport; ce != nil {
			exported, keep := ce.ExportCockpitItem(acc, rawCreds)
			if !keep || len(exported) == 0 {
				continue
			}
			item = exported
		} else {
			item = fallbackCockpitItem(acc, rawCreds)
		}
		if stripPersonal {
			stripCockpitPersonalMeta(item)
		}
		byPlat[acc.Platform] = append(byPlat[acc.Platform], item)
		total++
	}
	return byPlat, total
}

func (s *Service) buildCockpitExportPayload(ctx context.Context, plat string, byPlat map[string][]map[string]any, stripPersonal bool) any {
	if plat != "all" {
		return byPlat[plat]
	}
	platformsObj := make(map[string]any, len(byPlat))
	for pID, items := range byPlat {
		platformsObj[pID] = map[string]any{"accounts": items}
	}
	root := map[string]any{
		"type":        "account-transfer",
		"version":     "1.0",
		"source":      "motehalo",
		"app_version": foundation.AppVersion(),
		"exported_at": time.Now().UTC().Format(time.RFC3339),
		"platforms":   platformsObj,
	}
	if !stripPersonal {
		if groups, gErr := s.repo.ListGroups(ctx, "all"); gErr == nil && len(groups) > 0 {
			root["groups"] = groups
		}
	}
	return root
}

func fallbackCockpitItem(acc spi.StoredAccount, rawCreds json.RawMessage) map[string]any {
	item := map[string]any{
		"id":    acc.ID,
		"email": acc.Identity,
	}
	if acc.DisplayName != "" {
		item["name"] = acc.DisplayName
	}
	if len(acc.Tags) > 0 {
		item["tags"] = acc.Tags
	}
	if acc.Notes != "" {
		item["notes"] = acc.Notes
	}
	if len(rawCreds) > 0 {
		var cm map[string]any
		if json.Unmarshal(rawCreds, &cm) == nil {
			for k, v := range cm {
				item[k] = v
			}
		}
	}
	return item
}

func stripCockpitPersonalMeta(m map[string]any) {
	delete(m, "tags")
	delete(m, "notes")
	delete(m, "account_note")
	delete(m, "last_switched_at")
	delete(m, "created_at")
	delete(m, "last_used")
}
