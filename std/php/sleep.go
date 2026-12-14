package php

import (
	"fmt"
	"time"

	"github.com/php-any/origami/data"
	"github.com/php-any/origami/node"
)

func NewSleepFunction() data.FuncStmt {
	return &SleepFunction{}
}

type SleepFunction struct{}

func (f *SleepFunction) Call(ctx data.Context) (data.GetValue, data.Control) {
	v, ctl := ctx.GetVariableValue(node.NewVariable(nil, "seconds", 0, data.Int{}))
	if ctl != nil {
		return nil, ctl
	}
	ai, ok := v.(data.AsInt)
	if !ok || ai == nil {
		return nil, data.NewTypeError(nil, fmt.Errorf("sleep(): Argument #1 ($seconds) must be of type int"))
	}
	i, err := ai.AsInt()
	if err != nil {
		return nil, data.NewTypeError(nil, err)
	}
	if i < 0 {
		return nil, data.NewErrorThrowByName(nil, fmt.Errorf("sleep(): Argument #1 ($seconds) must be greater than or equal to 0"), "ValueError")
	}
	data.WaitRequest(ctx.GoContext(), time.Duration(i)*time.Second)
	return data.NewIntValue(0), nil
}
func (f *SleepFunction) GetName() string {
	return "sleep"
}

var sleepFunctionGetParams = []data.GetValue{
	node.NewParameter(nil, "seconds", 0, nil, nil),
}

func (f *SleepFunction) GetParams() []data.GetValue {
	return sleepFunctionGetParams
}

var sleepFunctionGetVariables = []data.Variable{
	node.NewVariable(nil, "seconds", 0, data.Int{}),
}

func (f *SleepFunction) GetVariables() []data.Variable {
	return sleepFunctionGetVariables
}
