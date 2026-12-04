package adminapi

import (
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/talkincode/toughradius/v9/internal/secretvault"
	"github.com/talkincode/toughradius/v9/internal/webserver"
)

// Managed secret administration. Plaintext is accepted only on write; all
// reads return metadata/fingerprints and the append-only audit ledger.

type secretPayload struct {
	Type  string `json:"type" validate:"required"`
	Ref   string `json:"ref" validate:"required,max=100"`
	Value string `json:"value" validate:"required"`
}

func secretProvider(c echo.Context) (*secretvault.Provider, error) {
	return secretvault.New(GetDB(c))
}

func secretActorAndIP(c echo.Context) (string, string) {
	actor := "system"
	if operator, err := resolveOperatorFromContext(c); err == nil && operator != nil && operator.Username != "" {
		actor = operator.Username
	}
	ip := c.RealIP()
	return actor, ip
}

// ListSecrets returns metadata only, never ciphertext or plaintext.
func ListSecrets(c echo.Context) error {
	provider, err := secretProvider(c)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "SECRET_PROVIDER_FAILED", "Failed to initialize secret provider", err.Error())
	}
	items, err := provider.List(c.Request().Context())
	if err != nil {
		return fail(c, http.StatusInternalServerError, "SECRET_LIST_FAILED", "Failed to list secrets", nil)
	}
	return ok(c, items)
}

// StoreSecret creates or rotates one managed secret.
func StoreSecret(c echo.Context) error {
	var payload secretPayload
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "Unable to parse request", nil)
	}
	if err := c.Validate(&payload); err != nil {
		return handleValidationError(c, err)
	}
	reference, err := secretvault.Reference(payload.Type, payload.Ref)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_SECRET_REFERENCE", "Invalid secret type or reference", err.Error())
	}
	provider, err := secretProvider(c)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "SECRET_PROVIDER_FAILED", "Failed to initialize secret provider", err.Error())
	}
	actor, ip := secretActorAndIP(c)
	version, fingerprint, err := provider.Store(c.Request().Context(), payload.Type, payload.Ref, payload.Value, actor, ip)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "SECRET_STORE_FAILED", "Failed to store secret", nil)
	}
	return ok(c, map[string]interface{}{
		"reference":   reference,
		"type":        payload.Type,
		"ref":         payload.Ref,
		"version":     version,
		"fingerprint": fingerprint,
	})
}

// GetSecretAudit returns the lifecycle ledger for one secret.
func GetSecretAudit(c echo.Context) error {
	secretType, ref := c.Param("type"), c.Param("ref")
	provider, err := secretProvider(c)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "SECRET_PROVIDER_FAILED", "Failed to initialize secret provider", err.Error())
	}
	items, err := provider.Audit(c.Request().Context(), secretType, ref)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_SECRET_REFERENCE", "Invalid secret type or reference", err.Error())
	}
	return ok(c, items)
}

func registerSecretRoutes() {
	webserver.ApiGET("/system/secrets", ListSecrets, requireAdmin())
	webserver.ApiPOST("/system/secrets", StoreSecret, requireAdmin())
	webserver.ApiGET("/system/secrets/:type/:ref/audit", GetSecretAudit, requireAdmin())
}


// storeManagedSecret writes an external credential through SecretVault and
// returns only its typed reference for persistence in the owning configuration row.
func storeManagedSecret(c echo.Context, secretType, ref, value string) (string, error) {
	if value == "" {
		return "", nil
	}
	reference, err := secretvault.Reference(secretType, ref)
	if err != nil {
		return "", err
	}
	provider, err := secretProvider(c)
	if err != nil {
		return "", err
	}
	actor, ip := secretActorAndIP(c)
	if _, _, err := provider.Store(c.Request().Context(), secretType, ref, value, actor, ip); err != nil {
		return "", err
	}
	return reference, nil
}


// rotateManagedSecret writes a new version under the existing typed reference,
// so SecretVault retires the previous active version instead of leaving an
// orphaned active credential after every admin update.
func rotateManagedSecret(c echo.Context, secretType, currentReference, fallbackRef, value string) (string, error) {
	if value == "" {
		return "", nil
	}
	ref := fallbackRef
	if currentReference != "" {
		actualType, actualRef, ok := secretvault.ParseReference(currentReference)
		if !ok {
			return "", secretvault.ErrInvalidReference
		}
		if actualType != secretType {
			return "", secretvault.ErrInvalidType
		}
		ref = actualRef
	}
	return storeManagedSecret(c, secretType, ref, value)
}
