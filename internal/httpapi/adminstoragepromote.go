package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
	"github.com/Ervisio/ErvisioRepo/internal/storage/storagecfg"
)

func (s *v1Server) PromoteAdminStorageTarget(ctx context.Context, req v1gen.PromoteAdminStorageTargetRequestObject) (v1gen.PromoteAdminStorageTargetResponseObject, error) {
	if s.storageCfg == nil {
		return errStorageCfgUnavailable, nil
	}
	if req.Body == nil {
		return badRequest("a target is required"), nil
	}
	v, err := s.storageCfg.Promote(ctx, principal(ctx).UserID, clientOf(ctx).IP, req.Body.Target, deref(req.Body.Policies))
	var verr *storagecfg.ValidationError
	switch {
	case errors.As(err, &verr):
		return v1gen.PromoteAdminStorageTarget422ApplicationProblemPlusJSONResponse(storageProblem(verr)), nil
	case err != nil:
		return nil, err
	}
	return v1gen.PromoteAdminStorageTarget200JSONResponse(storageConfigDTO(v)), nil
}

func (s *v1Server) GetAdminStorageRelocation(ctx context.Context, _ v1gen.GetAdminStorageRelocationRequestObject) (v1gen.GetAdminStorageRelocationResponseObject, error) {
	if s.storageCfg == nil {
		return errStorageCfgUnavailable, nil
	}
	rels, err := s.storageCfg.Relocations(ctx)
	if err != nil {
		return nil, err
	}
	out := v1gen.StorageRelocation{Policies: make([]v1gen.StorageRelocationPolicy, 0, len(rels))}
	for _, r := range rels {
		out.Policies = append(out.Policies, v1gen.StorageRelocationPolicy{
			Policy: r.Policy, From: r.From, To: r.To, Keep: r.Keep, State: v1gen.StorageRelocationPolicyState(r.State),
			ObjectsLeft: r.ObjectsLeft, BytesLeft: r.BytesLeft, ObjectsTotal: r.ObjectsTotal, BytesTotal: r.BytesTotal,
			Moved: r.Moved, MovedBytes: r.MovedBytes, Failed: r.Failed, LastError: optString(r.LastError),
			StartedAt: r.StartedAt, LastRunAt: optTime(r.LastRunAt), FinishedAt: optTime(r.FinishedAt),
		})
	}
	return v1gen.GetAdminStorageRelocation200JSONResponse(out), nil
}

func optTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func (p problemResponse) VisitPromoteAdminStorageTargetResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitGetAdminStorageRelocationResponse(w http.ResponseWriter) error {
	return p.write(w)
}
