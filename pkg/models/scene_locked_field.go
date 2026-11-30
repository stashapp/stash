package models

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
)

// SceneLockableField is a scene field that the user can lock against changes.
type SceneLockableField string

const (
	SceneLockableFieldTitle          SceneLockableField = "TITLE"
	SceneLockableFieldCode           SceneLockableField = "CODE"
	SceneLockableFieldDetails        SceneLockableField = "DETAILS"
	SceneLockableFieldDirector       SceneLockableField = "DIRECTOR"
	SceneLockableFieldDate           SceneLockableField = "DATE"
	SceneLockableFieldProductionDate SceneLockableField = "PRODUCTION_DATE"
	SceneLockableFieldStudio         SceneLockableField = "STUDIO"
	SceneLockableFieldUrls           SceneLockableField = "URLS"
	SceneLockableFieldPerformers     SceneLockableField = "PERFORMERS"
	SceneLockableFieldTags           SceneLockableField = "TAGS"
	SceneLockableFieldGroups         SceneLockableField = "GROUPS"
	SceneLockableFieldGalleries      SceneLockableField = "GALLERIES"
)

// sceneLockableFieldDef describes how a ScenePartial affects a lockable field.
type sceneLockableFieldDef struct {
	field SceneLockableField
	// changed returns true if p would change the field on s
	changed func(s *Scene, p ScenePartial) bool
	// clear removes the field from p
	clear func(p *ScenePartial)
}

// sceneLockableFieldDefs is the single list of lockable fields. A new lockable
// field needs a constant above and an entry here.
var sceneLockableFieldDefs = []sceneLockableFieldDef{
	{
		SceneLockableFieldTitle,
		func(s *Scene, p ScenePartial) bool { return stringChanged(s.Title, p.Title) },
		func(p *ScenePartial) { p.Title = OptionalString{} },
	},
	{
		SceneLockableFieldCode,
		func(s *Scene, p ScenePartial) bool { return stringChanged(s.Code, p.Code) },
		func(p *ScenePartial) { p.Code = OptionalString{} },
	},
	{
		SceneLockableFieldDetails,
		func(s *Scene, p ScenePartial) bool { return stringChanged(s.Details, p.Details) },
		func(p *ScenePartial) { p.Details = OptionalString{} },
	},
	{
		SceneLockableFieldDirector,
		func(s *Scene, p ScenePartial) bool { return stringChanged(s.Director, p.Director) },
		func(p *ScenePartial) { p.Director = OptionalString{} },
	},
	{
		SceneLockableFieldDate,
		func(s *Scene, p ScenePartial) bool { return dateChanged(s.Date, p.Date) },
		func(p *ScenePartial) { p.Date = OptionalDate{} },
	},
	{
		SceneLockableFieldProductionDate,
		func(s *Scene, p ScenePartial) bool { return dateChanged(s.ProductionDate, p.ProductionDate) },
		func(p *ScenePartial) { p.ProductionDate = OptionalDate{} },
	},
	{
		SceneLockableFieldStudio,
		func(s *Scene, p ScenePartial) bool {
			return p.StudioID.Set && !intPtrEqual(s.StudioID, p.StudioID.Ptr())
		},
		func(p *ScenePartial) { p.StudioID = OptionalInt{} },
	},
	{
		SceneLockableFieldUrls,
		func(s *Scene, p ScenePartial) bool {
			return p.URLs != nil && !slices.Equal(s.URLs.List(), p.URLs.Apply(s.URLs.List()))
		},
		func(p *ScenePartial) { p.URLs = nil },
	},
	{
		SceneLockableFieldPerformers,
		func(s *Scene, p ScenePartial) bool {
			return len(p.PerformerIDs.ImpactedIDs(s.PerformerIDs.List())) > 0
		},
		func(p *ScenePartial) { p.PerformerIDs = nil },
	},
	{
		SceneLockableFieldTags,
		func(s *Scene, p ScenePartial) bool { return len(p.TagIDs.ImpactedIDs(s.TagIDs.List())) > 0 },
		func(p *ScenePartial) { p.TagIDs = nil },
	},
	{
		SceneLockableFieldGroups,
		func(s *Scene, p ScenePartial) bool { return groupsChanged(s.Groups.List(), p.GroupIDs) },
		func(p *ScenePartial) { p.GroupIDs = nil },
	},
	{
		SceneLockableFieldGalleries,
		func(s *Scene, p ScenePartial) bool {
			return len(p.GalleryIDs.ImpactedIDs(s.GalleryIDs.List())) > 0
		},
		func(p *ScenePartial) { p.GalleryIDs = nil },
	},
}

var AllSceneLockableField = func() []SceneLockableField {
	ret := make([]SceneLockableField, len(sceneLockableFieldDefs))
	for i, d := range sceneLockableFieldDefs {
		ret[i] = d.field
	}
	return ret
}()

func (e SceneLockableField) IsValid() bool {
	return slices.Contains(AllSceneLockableField, e)
}

func (e SceneLockableField) String() string {
	return string(e)
}

func (e *SceneLockableField) UnmarshalGQL(v interface{}) error {
	str, ok := v.(string)
	if !ok {
		return fmt.Errorf("enums must be strings")
	}

	*e = SceneLockableField(str)
	if !e.IsValid() {
		return fmt.Errorf("%s is not a valid SceneLockableField", str)
	}
	return nil
}

func (e SceneLockableField) MarshalGQL(w io.Writer) {
	fmt.Fprint(w, strconv.Quote(e.String()))
}

// IsLocked returns true if f is locked on s. s must have its LockedFields loaded.
func (s *Scene) IsLocked(f SceneLockableField) bool {
	return slices.Contains(s.LockedFields.List(), f)
}

// LoadIsLocked loads the locked fields of s if needed and returns true if f is locked.
func (s *Scene) LoadIsLocked(ctx context.Context, l LockedFieldLoader, f SceneLockableField) (bool, error) {
	if err := s.LoadLockedFields(ctx, l); err != nil {
		return false, fmt.Errorf("loading locked fields: %w", err)
	}
	return s.IsLocked(f), nil
}

type LockStateLoader interface {
	LockedFieldLoader
	URLLoader
	PerformerIDLoader
	TagIDLoader
	SceneGroupLoader
	GalleryIDLoader
}

// LoadLockState loads the relationships needed by LockViolations.
// Relationship fields are only loaded when locked.
func (s *Scene) LoadLockState(ctx context.Context, l LockStateLoader) error {
	if err := s.LoadLockedFields(ctx, l); err != nil {
		return fmt.Errorf("loading locked fields: %w", err)
	}
	if err := s.LoadURLs(ctx, l); err != nil {
		return fmt.Errorf("loading urls: %w", err)
	}
	if s.IsLocked(SceneLockableFieldPerformers) {
		if err := s.LoadPerformerIDs(ctx, l); err != nil {
			return fmt.Errorf("loading performers: %w", err)
		}
	}
	if s.IsLocked(SceneLockableFieldTags) {
		if err := s.LoadTagIDs(ctx, l); err != nil {
			return fmt.Errorf("loading tags: %w", err)
		}
	}
	if s.IsLocked(SceneLockableFieldGroups) {
		if err := s.LoadGroups(ctx, l); err != nil {
			return fmt.Errorf("loading groups: %w", err)
		}
	}
	if s.IsLocked(SceneLockableFieldGalleries) {
		if err := s.LoadGalleryIDs(ctx, l); err != nil {
			return fmt.Errorf("loading galleries: %w", err)
		}
	}
	return nil
}

// LockViolations returns the fields that p would change while they are
// locked both before and after the update. s must have its lock state loaded
// (see LoadLockState).
func (s *Scene) LockViolations(p ScenePartial) []SceneLockableField {
	before := s.LockedFields.List()
	after := p.LockedFields.Apply(before)

	var ret []SceneLockableField
	for _, d := range sceneLockableFieldDefs {
		if slices.Contains(before, d.field) && slices.Contains(after, d.field) && d.changed(s, p) {
			ret = append(ret, d.field)
		}
	}

	return ret
}

// RemoveLockedFields unsets the fields in p that would change a locked field
// of s, returning the fields that were removed. Used by writers that should
// skip locked fields rather than fail.
func (s *Scene) RemoveLockedFields(p *ScenePartial) []SceneLockableField {
	v := s.LockViolations(*p)
	for _, d := range sceneLockableFieldDefs {
		if slices.Contains(v, d.field) {
			d.clear(p)
		}
	}

	return v
}

// groupsChanged mirrors the add/remove/set semantics of the scenes_groups store.
func groupsChanged(existing []GroupsScenes, u *UpdateGroupIDs) bool {
	if u == nil {
		return false
	}

	has := func(list []GroupsScenes, v GroupsScenes, matchIndex bool) bool {
		return slices.ContainsFunc(list, func(e GroupsScenes) bool {
			return e.GroupID == v.GroupID && (!matchIndex || intPtrEqual(e.SceneIndex, v.SceneIndex))
		})
	}

	switch u.Mode {
	case RelationshipUpdateModeAdd:
		// the store ignores groups that are already linked, so existing
		// groups keep their scene index
		for _, v := range u.Groups {
			if !has(existing, v, false) {
				return true
			}
		}
	case RelationshipUpdateModeRemove:
		for _, v := range u.Groups {
			if has(existing, v, false) {
				return true
			}
		}
	case RelationshipUpdateModeSet:
		if len(existing) != len(u.Groups) {
			return true
		}
		for _, v := range u.Groups {
			if !has(existing, v, true) {
				return true
			}
		}
	}

	return false
}

func stringChanged(existing string, v OptionalString) bool {
	// a null value clears the field
	return v.Set && v.Value != existing
}

func dateChanged(existing *Date, v OptionalDate) bool {
	if !v.Set {
		return false
	}

	n := v.Ptr()
	if existing == nil || n == nil {
		return existing != n
	}

	return existing.String() != n.String()
}

func intPtrEqual(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
