package codec

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBuildInjectedAuthMatchesOfficialTraeSchema(t *testing.T) {
	spec := SpecForVariant(VariantCN)
	existing := map[string]any{
		"officialUnknownField": "keepTop",
		"account": map[string]any{
			"unknownAccField": "keepAcc",
		},
		"userRegion": map[string]any{
			"unknownRegionField": "keepReg",
		},
	}
	authRaw := BuildInjectedAuth(InjectAuthInput{
		RawJSON:     `{"loginHost":"https://www.trae.cn","host":"https://api.trae.cn","deviceInfo":{"DeviceID":"0"}}`,
		ProfileJSON: `{"Result":{"UserID":"u_cn_1","Email":"Dev@Trae.CN","ScreenName":"DevCN","StoreRegion":"china-north","AIRegion":"cn","AvatarUrl":"https://cdn/a.png","StoreCountry":"CN"}}`,
		ExistingAuth: existing,
		Identity:    "dev@trae.cn",
		UserID:      "u_cn_1",
		Nickname:    "DevCN",
		Spec:        spec,
		AccessToken: "at_fresh",
		RefreshToken: "rt_fresh",
	})

	if authRaw["officialUnknownField"] != "keepTop" {
		t.Fatalf("expected existing unknown top field preserved, got %+v", authRaw)
	}
	if authRaw["host"] != APIOriginCN || authRaw["loginHost"] != APIOriginCN {
		t.Fatalf("expected host & loginHost normalized to %s, got host=%v loginHost=%v", APIOriginCN, authRaw["host"], authRaw["loginHost"])
	}
	for _, tsKey := range []string{"expiredAt", "refreshExpiredAt", "tokenReleaseAt"} {
		v, _ := authRaw[tsKey].(string)
		if v == "" || !strings.HasSuffix(v, "Z") {
			t.Fatalf("expected ISO UTC %s, got %q", tsKey, v)
		}
	}
	if authRaw["platformName"] != "Trae CN" || authRaw["authDomain"] != "www.trae.cn" {
		t.Fatalf("missing platform metadata: %+v", authRaw)
	}

	accObj, _ := authRaw["account"].(map[string]any)
	if accObj["scope"] != "marscode" || accObj["loginScope"] != "trae" {
		t.Fatalf("unexpected account scope/loginScope: %+v", accObj)
	}
	if accObj["storeRegion"] != "CN" || accObj["userTag"] != "cn" || accObj["unknownAccField"] != "keepAcc" {
		t.Fatalf("unexpected account region/tag/preserve: %+v", accObj)
	}
	if accObj["avatar_url"] != "https://cdn/a.png" || accObj["storeCountryCode"] != "CN" {
		t.Fatalf("missing profile fields in account: %+v", accObj)
	}

	urObj, _ := authRaw["userRegion"].(map[string]any)
	if urObj["region"] != "CN" || urObj["_aiRegion"] != "CN" || urObj["unknownRegionField"] != "keepReg" {
		t.Fatalf("unexpected userRegion: %+v", urObj)
	}
}

func TestAttachStorageAuxFieldsDeviceIDProviderAndServerFilter(t *testing.T) {
	spec := SpecForVariant(VariantCN)
	root := map[string]any{
		ServerStoragePrefix + "icube.custom":     `{"entitlementInfo":{}}`,
		DeviceKeyStoragePrefix + "123456789012345": "old_enc",
	}
	if got := DetectStorageProviderID(root); got != "icube.custom" {
		t.Fatalf("expected provider fallback from server key, got %q", got)
	}

	kp, err := GenerateDeviceKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	kpJSON, _ := json.Marshal(kp)
	AttachStorageAuxFields(root, AuxStorageInput{
		ProviderID:    "icube.custom",
		UserID:        "u1",
		DeviceKeyPair: string(kpJSON),
		ServerRaw:     `{"Result":{"IsLogin":true}}`,
		Spec:          spec,
	}, map[string]any{"deviceInfo": map[string]any{"DeviceID": "0"}})

	if _, bad := root[DeviceKeyStoragePrefix+"0"]; bad {
		t.Fatalf("must not write icube-dc:0 device key")
	}
	decDK := ParseStorageObject(root[DeviceKeyStoragePrefix+"123456789012345"])
	if decDK == nil || decDK["privateKeyPEM"] != kp.PrivateKeyPEM {
		t.Fatalf("expected device key written under existing numeric device id, got %+v", decDK)
	}
	if root[ServerStoragePrefix+"icube.custom"] != `{"entitlementInfo":{}}` {
		t.Fatalf("non-official serverRaw should not overwrite iCubeServerData://")
	}
}

func TestResolveOAuthDeviceIdentityShapesAndOfficialRefreshWindow(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.json")
	midCN, didCN := ResolveOAuthDeviceIdentity(missing, true)
	if len(midCN) != 64 || len(didCN) != 15 || !IsValidNumericDeviceID(didCN) {
		t.Fatalf("invalid CN device shape: mid=%q(%d) did=%q(%d)", midCN, len(midCN), didCN, len(didCN))
	}
	midGL, didGL := ResolveOAuthDeviceIdentity(missing, false)
	if len(midGL) != 32 || len(didGL) != 19 || !IsValidNumericDeviceID(didGL) {
		t.Fatalf("invalid Global device shape: mid=%q(%d) did=%q(%d)", midGL, len(midGL), didGL, len(didGL))
	}

	stor := filepath.Join(dir, "storage.json")
	_ = os.WriteFile(stor, []byte(`{"telemetry.machineId":"real-mid","iCubeAuthInfo://icube-dc:987654321098765":"x"}`), 0o600)
	gotMid, gotDid := ResolveOAuthDeviceIdentity(stor, true)
	if gotMid != "real-mid" || gotDid != "987654321098765" {
		t.Fatalf("expected local storage identity reused, got mid=%q did=%q", gotMid, gotDid)
	}

	now := time.Now().UTC().UnixMilli()
	if !ShouldRefreshTokenByOfficialWindow("at", 0, nil, nil, nil, now) {
		t.Fatal("missing expiry should require refresh")
	}
	if !ShouldRefreshTokenByOfficialWindow("at", now+2*time.Hour.Milliseconds(), nil, nil, nil, now) {
		t.Fatal("within 24h window should require refresh")
	}
	if ShouldRefreshTokenByOfficialWindow("at", now+72*time.Hour.Milliseconds(), nil, nil, nil, now) {
		t.Fatal("fresh 72h token should not require refresh")
	}
}
