package external

type ESPN_OddsLineValue struct {
	Line string `json:"line"`
	Odds string `json:"odds"`
}

type ESPN_OddsTeamLine struct {
	Close ESPN_OddsLineValue `json:"close"`
	Open  ESPN_OddsLineValue `json:"open"`
}

type ESPN_OddsMarket struct {
	DisplayName      string            `json:"displayName"`
	ShortDisplayName string            `json:"shortDisplayName"`
	Home             ESPN_OddsTeamLine `json:"home"`
	Away             ESPN_OddsTeamLine `json:"away"`
	Draw             ESPN_OddsTeamLine `json:"draw"`
}

type ESPN_Odds struct {
	Provider struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Priority int    `json:"priority"`
	} `json:"provider"`
	Details      string  `json:"details"`
	OverUnder    float64 `json:"overUnder"`
	Spread       float64 `json:"spread"`
	AwayTeamOdds struct {
		Favorite   bool    `json:"favorite"`
		Underdog   bool    `json:"underdog"`
		MoneyLine  int     `json:"moneyLine"`
		SpreadOdds float64 `json:"spreadOdds"`
		Team       struct {
			ID           string `json:"id"`
			UID          string `json:"uid"`
			Abbreviation string `json:"abbreviation"`
			Name         string `json:"name"`
			DisplayName  string `json:"displayName"`
			Logo         string `json:"logo"`
		} `json:"team"`
	} `json:"awayTeamOdds"`
	HomeTeamOdds struct {
		Favorite   bool    `json:"favorite"`
		Underdog   bool    `json:"underdog"`
		MoneyLine  int     `json:"moneyLine"`
		SpreadOdds float64 `json:"spreadOdds"`
		Team       struct {
			ID           string `json:"id"`
			UID          string `json:"uid"`
			Abbreviation string `json:"abbreviation"`
			Name         string `json:"name"`
			DisplayName  string `json:"displayName"`
			Logo         string `json:"logo"`
		} `json:"team"`
	} `json:"homeTeamOdds"`
	AwayAthleteOdds struct {
		Favorite  bool `json:"favorite"`
		Underdog  bool `json:"underdog"`
		MoneyLine int  `json:"moneyLine"`
		Athlete   struct {
			ID          string `json:"id"`
			DisplayName string `json:"displayName"`
			ShortName   string `json:"shortName"`
		} `json:"athlete"`
	} `json:"awayAthleteOdds"`
	HomeAthleteOdds struct {
		Favorite  bool `json:"favorite"`
		Underdog  bool `json:"underdog"`
		MoneyLine int  `json:"moneyLine"`
		Athlete   struct {
			ID          string `json:"id"`
			DisplayName string `json:"displayName"`
			ShortName   string `json:"shortName"`
		} `json:"athlete"`
	} `json:"homeAthleteOdds"`
	Moneyline   ESPN_OddsMarket `json:"moneyline"`
	PointSpread ESPN_OddsMarket `json:"pointSpread"`
	DrawOdds    struct {
		MoneyLine int `json:"moneyLine"`
	} `json:"drawOdds"`
	Open struct {
		Over struct {
			Value                 float64 `json:"value"`
			DisplayValue          string  `json:"displayValue"`
			AlternateDisplayValue string  `json:"alternateDisplayValue"`
			Decimal               float64 `json:"decimal"`
			Fraction              string  `json:"fraction"`
			American              string  `json:"american"`
		} `json:"over"`
		Under struct {
			Value                 float64 `json:"value"`
			DisplayValue          string  `json:"displayValue"`
			AlternateDisplayValue string  `json:"alternateDisplayValue"`
			Decimal               float64 `json:"decimal"`
			Fraction              string  `json:"fraction"`
			American              string  `json:"american"`
		} `json:"under"`
		Total struct {
			Value                 float64 `json:"value"`
			DisplayValue          string  `json:"displayValue"`
			AlternateDisplayValue string  `json:"alternateDisplayValue"`
			Decimal               float64 `json:"decimal"`
			Fraction              string  `json:"fraction"`
			American              string  `json:"american"`
		} `json:"total"`
	} `json:"open"`
	Current struct {
		Over struct {
			Value                 float64 `json:"value"`
			DisplayValue          string  `json:"displayValue"`
			AlternateDisplayValue string  `json:"alternateDisplayValue"`
			Decimal               float64 `json:"decimal"`
			Fraction              string  `json:"fraction"`
			American              string  `json:"american"`
		} `json:"over"`
		Under struct {
			Value                 float64 `json:"value"`
			DisplayValue          string  `json:"displayValue"`
			AlternateDisplayValue string  `json:"alternateDisplayValue"`
			Decimal               float64 `json:"decimal"`
			Fraction              string  `json:"fraction"`
			American              string  `json:"american"`
		} `json:"under"`
		Total struct {
			AlternateDisplayValue string `json:"alternateDisplayValue"`
			American              string `json:"american"`
		} `json:"total"`
	} `json:"current"`
}
