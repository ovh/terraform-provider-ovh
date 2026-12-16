package types

import (
	"context"
	"fmt"
	"math"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// TfTwoDecimalNumberType compares values at two decimal places.
type TfTwoDecimalNumberType struct {
	TfNumberType
}

func (t TfTwoDecimalNumberType) Equal(o attr.Type) bool {
	_, ok := o.(TfTwoDecimalNumberType)
	return ok
}

func (t TfTwoDecimalNumberType) String() string { return "TfTwoDecimalNumberType" }

func (t TfTwoDecimalNumberType) ValueType(context.Context) attr.Value {
	return TfTwoDecimalNumberValue{}
}

func (t TfTwoDecimalNumberType) ValueFromNumber(_ context.Context, in basetypes.NumberValue) (basetypes.NumberValuable, diag.Diagnostics) {
	return TfTwoDecimalNumberValue{TfNumberValue{NumberValue: in}}, nil
}

func (t TfTwoDecimalNumberType) ValueFromTerraform(ctx context.Context, in tftypes.Value) (attr.Value, error) {
	v, err := t.NumberType.ValueFromTerraform(ctx, in)
	if err != nil {
		return nil, err
	}
	n, ok := v.(basetypes.NumberValue)
	if !ok {
		return nil, fmt.Errorf("unexpected value type of %T", v)
	}
	return TfTwoDecimalNumberValue{TfNumberValue{NumberValue: n}}, nil
}

type TfTwoDecimalNumberValue struct {
	TfNumberValue
}

var _ basetypes.NumberValuableWithSemanticEquals = TfTwoDecimalNumberValue{}

func (v TfTwoDecimalNumberValue) Type(context.Context) attr.Type { return TfTwoDecimalNumberType{} }

func (v TfTwoDecimalNumberValue) Equal(o attr.Value) bool {
	other, ok := o.(TfTwoDecimalNumberValue)
	return ok && v.NumberValue.Equal(other.NumberValue)
}

func (v TfTwoDecimalNumberValue) NumberSemanticEquals(_ context.Context, o basetypes.NumberValuable) (bool, diag.Diagnostics) {
	other, ok := o.(TfTwoDecimalNumberValue)
	if !ok || v.IsNull() || v.IsUnknown() || other.IsNull() || other.IsUnknown() {
		return false, nil
	}
	a, _ := v.ValueBigFloat().Float64()
	b, _ := other.ValueBigFloat().Float64()
	return math.Round(a*100) == math.Round(b*100), nil
}
