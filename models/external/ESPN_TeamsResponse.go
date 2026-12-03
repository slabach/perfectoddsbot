package external

type ESPN_TeamsResponse struct {
	Sports []struct {
		Leagues []struct {
			Teams []struct {
				Team struct {
					ID               string `json:"id"`
					Abbreviation     string `json:"abbreviation"`
					DisplayName      string `json:"displayName"`
					ShortDisplayName string `json:"shortDisplayName"`
					Name             string `json:"name"`
					Location         string `json:"location"`
					Logos            []struct {
						Href string `json:"href"`
					} `json:"logos"`
				} `json:"team"`
			} `json:"teams"`
		} `json:"leagues"`
	} `json:"sports"`
}

// ESPN_SummaryResponse represents the header section of ESPN's event summary endpoint
// (https://site.api.espn.com/apis/site/v2/sports/{sport}/{league}/summary?event={id}),
// used as a fallback when a locked bet has aged off the current scoreboard.
type ESPN_SummaryResponse struct {
	Header struct {
		ID           string      `json:"id"`
		Competitions []ESPN_Comp `json:"competitions"`
	} `json:"header"`
}
