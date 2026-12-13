package project

type ProjectProfile struct {
	Application  string `json:"application"`
	Architecture string `json:"architecture"`
	Languages    string `json:"languages"`
	Frameworks   string `json:"frameworks"`
	Storage      string `json:"storage"`
	Capabilities string `json:"capabilities"`
	Exclude      string `json:"exclude"`
	Instructions string `json:"instructions"`
}

type ProjectTool struct {
	Enabled bool   `json:"enabled"`
	Notes   string `json:"notes"`
}

type ProjectEnvironment struct {
	Name   string `json:"name"`
	Access string `json:"access"`
	Target string `json:"target"`
	Tools  string `json:"tools"`
}
