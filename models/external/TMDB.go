package external

type TMDBSearchResponse struct {
	Page         int                `json:"page"`
	Results      []TMDBSearchResult `json:"results"`
	TotalPages   int                `json:"total_pages"`
	TotalResults int                `json:"total_results"`
}

type TMDBSearchResult struct {
	ID           int     `json:"id"`
	MediaType    string  `json:"media_type"`
	Title        string  `json:"title"`
	Name         string  `json:"name"`
	ReleaseDate  string  `json:"release_date"`
	FirstAirDate string  `json:"first_air_date"`
	Overview     string  `json:"overview"`
	PosterPath   string  `json:"poster_path"`
	VoteAverage  float64 `json:"vote_average"`
	Popularity   float64 `json:"popularity"`
}

type TMDBFindResponse struct {
	MovieResults []TMDBSearchResult `json:"movie_results"`
	TVResults    []TMDBSearchResult `json:"tv_results"`
}

type TMDBGenre struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type TMDBVideo struct {
	Key      string `json:"key"`
	Site     string `json:"site"`
	Type     string `json:"type"`
	Official bool   `json:"official"`
}

type TMDBVideosResponse struct {
	Results []TMDBVideo `json:"results"`
}

type TMDBExternalIDs struct {
	IMDbID string `json:"imdb_id"`
}

type TMDBProvider struct {
	ProviderID   int    `json:"provider_id"`
	ProviderName string `json:"provider_name"`
	LogoPath     string `json:"logo_path"`
}

type TMDBRegionProviders struct {
	Link     string         `json:"link"`
	Flatrate []TMDBProvider `json:"flatrate"`
	Rent     []TMDBProvider `json:"rent"`
	Buy      []TMDBProvider `json:"buy"`
	Free     []TMDBProvider `json:"free"`
	Ads      []TMDBProvider `json:"ads"`
}

type TMDBWatchProvidersResponse struct {
	Results map[string]TMDBRegionProviders `json:"results"`
}

type TMDBMovieDetails struct {
	ID             int                        `json:"id"`
	IMDbID         string                     `json:"imdb_id"`
	Title          string                     `json:"title"`
	Overview       string                     `json:"overview"`
	PosterPath     string                     `json:"poster_path"`
	ReleaseDate    string                     `json:"release_date"`
	Runtime        int                        `json:"runtime"`
	VoteAverage    float64                    `json:"vote_average"`
	Genres         []TMDBGenre                `json:"genres"`
	Videos         TMDBVideosResponse         `json:"videos"`
	ExternalIDs    TMDBExternalIDs            `json:"external_ids"`
	WatchProviders TMDBWatchProvidersResponse `json:"watch/providers"`
}

type TMDBTVDetails struct {
	ID               int                        `json:"id"`
	Name             string                     `json:"name"`
	Overview         string                     `json:"overview"`
	PosterPath       string                     `json:"poster_path"`
	FirstAirDate     string                     `json:"first_air_date"`
	EpisodeRunTime   []int                      `json:"episode_run_time"`
	NumberOfSeasons  int                        `json:"number_of_seasons"`
	NumberOfEpisodes int                        `json:"number_of_episodes"`
	VoteAverage      float64                    `json:"vote_average"`
	Genres           []TMDBGenre                `json:"genres"`
	Videos           TMDBVideosResponse         `json:"videos"`
	ExternalIDs      TMDBExternalIDs            `json:"external_ids"`
	WatchProviders   TMDBWatchProvidersResponse `json:"watch/providers"`
}

type TMDBEpisode struct {
	ID            int     `json:"id"`
	EpisodeNumber int     `json:"episode_number"`
	SeasonNumber  int     `json:"season_number"`
	Name          string  `json:"name"`
	Overview      string  `json:"overview"`
	StillPath     string  `json:"still_path"`
	AirDate       string  `json:"air_date"`
	Runtime       int     `json:"runtime"`
	VoteAverage   float64 `json:"vote_average"`
}

type TMDBSeasonResponse struct {
	ID           int           `json:"id"`
	Name         string        `json:"name"`
	Overview     string        `json:"overview"`
	SeasonNumber int           `json:"season_number"`
	PosterPath   string        `json:"poster_path"`
	AirDate      string        `json:"air_date"`
	Episodes     []TMDBEpisode `json:"episodes"`
}
