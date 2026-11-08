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
		Capability: "Application information only; environment commands are not implemented.",
	}
}
