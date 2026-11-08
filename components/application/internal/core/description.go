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
		Capability: "Native up applies one Feature profile; the distroless image provides help information only.",
	}
}
