package agcli

import (
	"encoding/json"
	"os"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/feature/antigravity/proto"
)

type renewedToken struct {
	access, refresh, idToken string
	expirySec                int64
}

func readCLIRenewedToken(tokenFile, oldAccess, oldRefresh, oldID string, oldExpiry int64) (renewedToken, bool) {
	raw, err := os.ReadFile(tokenFile)
	if err != nil {
		return renewedToken{}, false
	}
	var pl proto.SystemCredentialPayload
	if json.Unmarshal(raw, &pl) != nil {
		return renewedToken{}, false
	}
	acc, ref, idTok := strings.TrimSpace(pl.Token.AccessToken), strings.TrimSpace(pl.Token.RefreshToken), strings.TrimSpace(pl.IDToken)
	expSec := hostenv.ParseTimestampMs(pl.Token.Expiry) / 1000
	if acc == "" || ref == "" || expSec <= time.Now().Unix() {
		return renewedToken{}, false
	}
	if acc == oldAccess && ref == oldRefresh && idTok == oldID && expSec == oldExpiry {
		return renewedToken{}, false
	}
	return renewedToken{access: acc, refresh: ref, idToken: idTok, expirySec: expSec}, true
}
