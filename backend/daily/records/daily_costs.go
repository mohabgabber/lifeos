package records

import (
	"encoding/json"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
)

func ValidateRecipeLinks(owner string, v DailyRecord) error {
	raw := v.Options["purchases"]
	if raw == "" {
		return nil
	}
	var links []dailymodel.RecipeLink
	if v.Kind != "recipe" || len(raw) > 9200 || json.Unmarshal([]byte(raw), &links) != nil {
		return platform.Bad("Check the recipe links")
	}
	_, err := dailymodel.ReadRecipeLinks(owner, links)
	return err
}
