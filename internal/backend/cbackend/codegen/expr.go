package codegen

type RawExpr struct {
	Code string
}

func Raw(code string) Expr {
	return RawExpr{Code: code}
}

func (RawExpr) expr() {}
func (e RawExpr) write(w *Writer) {
	w.Raw(e.Code)
}

type VarExpr struct {
	Name string
}

func Var(name string) Expr {
	return VarExpr{Name: name}
}

func (VarExpr) expr() {}
func (e VarExpr) write(w *Writer) {
	w.Raw(e.Name)
}

type CallExpr struct {
	Name string
	Args []Expr
}

func Call(name string, args ...Expr) Expr {
	return CallExpr{
		Name: name,
		Args: args,
	}
}

func (CallExpr) expr() {}

func (e CallExpr) write(w *Writer) {
	w.Raw(e.Name)
	w.Raw("(")

	for i, arg := range e.Args {
		if i > 0 {
			w.Raw(", ")
		}

		arg.write(w)
	}

	w.Raw(")")
}

// Sizeof строит "sizeof(value)" - value обычно Raw(typeName) (sizeof типа,
// не выражения) или Var(name) (sizeof переменной).
func Sizeof(value Expr) Expr {
	return CallExpr{Name: "sizeof", Args: []Expr{value}}
}

type PointerFieldExpr struct {
	Object Expr
	Field  string
}

func PointerField(object Expr, field string) Expr {
	return PointerFieldExpr{
		Object: object,
		Field:  field,
	}
}

func (PointerFieldExpr) expr() {}

func (e PointerFieldExpr) write(w *Writer) {
	e.Object.write(w)
	w.Raw("->")
	w.Raw(e.Field)
}

type AddressExpr struct {
	Value Expr
}

func Address(value Expr) Expr {
	return AddressExpr{Value: value}
}

func (AddressExpr) expr() {}

func (e AddressExpr) write(w *Writer) {
	w.Raw("&")
	e.Value.write(w)
}

type DerefExpr struct {
	Value Expr
}

func Deref(value Expr) Expr {
	return DerefExpr{Value: value}
}

func (DerefExpr) expr() {}

func (e DerefExpr) write(w *Writer) {
	w.Raw("*")
	e.Value.write(w)
}
