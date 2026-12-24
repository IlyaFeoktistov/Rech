package cbackend

import (
	"fmt"
	"strings"

	"github.com/IlyaFeoktistov/Rech/internal/ir"
	"github.com/IlyaFeoktistov/Rech/internal/rtmsg"
)

// jsonAnyDispatchCode - rech_json_serialize_any: "сериализовать JSON" для
// Значение - ветка по дескриптору типа содержимого. Примитивы - как без
// Значение, сущности и коллекции - из prog.JSONAnyTypes; остальное -
// паника НеверныйАргумент (тот же текст, что у interp).
func jsonAnyDispatchCode(ctx *irGenCtx, prog *ir.Program) string {
	var sb strings.Builder
	sb.WriteString("static void rech_json_serialize_any(rech_any_t v, rech_json_sb *sb) {\n")
	meta := func(t ir.Type) string { return "&" + reflectMetaVarFor(t) }
	fmt.Fprintf(&sb, "    if (v.type == %s) { rech_json_sb_puts(sb, \"null\"); return; }\n", meta(ir.TypeNullValue))
	primitives := []struct {
		t     ir.Type
		field string
	}{
		{ir.TypeInt, "i"}, {ir.TypeFloat, "f64"}, {ir.TypeFloat32, "f32"},
		{ir.TypeDecimal, "d"}, {ir.TypeString, "s"}, {ir.TypeBool, "b"},
	}
	for _, p := range primitives {
		fmt.Fprintf(&sb, "    if (v.type == %s) { %s(v.v.%s, sb); return; }\n", meta(p.t), jsonSerializerNameFor(p.t), p.field)
	}
	for _, t := range prog.JSONAnyTypes {
		arg := fmt.Sprintf("(%s *)v.v.ptr", mangleType(t.Entity))
		if _, isGeneric := ctx.generics[t.Entity]; !isGeneric {
			arg = fmt.Sprintf("(%s *)v.v.ptr", entityCName(ctx, t.Entity))
			if !ctx.entityIsRef(t.Entity) {
				arg = "*" + arg
			}
		}
		fmt.Fprintf(&sb, "    if (v.type == %s) { %s(%s, sb); return; }\n", meta(t), jsonSerializerNameFor(t), arg)
	}
	fmt.Fprintf(&sb, `    char msg[256];
    snprintf(msg, sizeof(msg), "%s", v.type->name);
    rech_panic_arg(msg);
}

`, escapeCString(rtmsg.JSONNotSerializable("%s")))
	return sb.String()
}
