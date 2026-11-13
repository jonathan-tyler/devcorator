package core

type Description struct {
	Name       string
	Purpose    string
	Capability string
}

func Describe() Description {
	return Description{
		Name:       "Devcorator",
		Purpose:    "Development environment decoration.",
		Capability: "Local registry management is available; environment decoration commands are not implemented.",
	}
}
