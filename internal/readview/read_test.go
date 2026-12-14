package readview

type result struct {
	Header
	Omitted    *Omission      `json:"omitted"`
	Turns      []Turn         `json:"turns"`
	Redactions map[string]int `json:"redactions"`
	Changed    bool           `json:"changed"`
}
