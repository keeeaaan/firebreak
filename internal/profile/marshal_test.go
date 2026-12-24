package profile

import "encoding/json"

func marshalProfile(p *Profile) ([]byte, error) { return json.MarshalIndent(p, "", "  ") }
