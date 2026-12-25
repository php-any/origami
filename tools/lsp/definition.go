package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/php-any/origami/data"
	"github.com/php-any/origami/node"
	"github.com/php-any/origami/tools/lsp/analysis"
	"github.com/php-any/origami/tools/lsp/defines"
	"github.com/sirupsen/logrus"
	"github.com/sourcegraph/jsonrpc2"
)

// 处理定义跳转请求
func handleTextDocumentDefinition(ctx context.Context, req *jsonrpc2.Request) (interface{}, error) {
	var params defines.DefinitionParams
	if err := json.Unmarshal(*req.Params, &params); err != nil {
		return nil, fmt.Errorf("failed to unmarshal definition params: %v", err)
	}

	uri := params.TextDocument.URI
	position := params.Position

	logrus.Infof("请求定义跳转：%s 位置 %d:%d; req: %v", uri, position.Line, position.Character, params)

	content := contentForURI(uri)
	fs := fileSymbolsForURI(uri)
	line := int(position.Line)
	char := int(position.Character)
	if decls := analysis.ResolveDeclsAt(analysisSession.Index, fs, line, char, content); len(decls) > 0 {
		locs := make([]*defines.Location, 0, len(decls))
		for _, d := range decls {
			loc := declToLocation(d)
			locs = append(locs, &loc)
		}
		logLSPResponse("textDocument/definition", locs, nil)
		return locs, nil
	}
	word := strings.TrimPrefix(getWordAtPosition(content, position), "$")
	if word != "" {
		if locs := definitionFromIndex(word); len(locs) > 0 {
			logLSPResponse("textDocument/definition", locs, nil)
			return locs, nil
		}
	}

	// Legacy AST path only if a prior full parse left an AST (edit path no longer does).
	doc, exists := documents[uri]
	if !exists || doc.AST == nil {
		return nil, nil
	}
	location := findDefinitionInAST(ctx, doc, position)
	logLSPResponse("textDocument/definition", location, nil)
	return location, nil
}

func definitionFromIndex(word string) []*defines.Location {
	decls := analysisSession.Index.LookupFQN(word)
	if len(decls) == 0 {
		decls = analysisSession.Index.LookupName(word)
	}
	if len(decls) == 0 {
		return nil
	}
	out := make([]*defines.Location, 0, len(decls))
	seen := map[string]struct{}{}
	for _, d := range decls {
		loc := declToLocation(d)
		key := fmt.Sprintf("%s:%d:%d", loc.URI, loc.Range.Start.Line, loc.Range.Start.Character)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		l := loc
		out = append(out, &l)
	}
	return out
}

// findDefinitionInAST 在 AST 中查找定义位置
func findDefinitionInAST(ctx context.Context, doc *DocumentInfo, position defines.Position) []*defines.Location {
	if doc.AST == nil {
		return nil
	}

	logrus.Debugf("开始查找定义，位置：(%d, %d)", position.Line, position.Character)

	// 使用 DocumentInfo.Foreach 查找光标位置的节点和对应的上下文
	var targetNode data.GetValue
	var targetCtx *LspContext
	doc.Foreach(func(lspCtx *LspContext, parent, child data.GetValue) bool {
		// 检查上下文是否已取消
		select {
		case <-ctx.Done():
			return false
		default:
		}

		chackAndSetTypeVariableDefinition(lspCtx, parent, child)
		// 检查当前节点是否包含光标位置
		if isPositionInRange(child, position) {
			// 如果找到包含位置的节点，选择最小的（最精确的）
			if pickSmallerNode(targetNode, child) == child {
				targetNode = child
				targetCtx = lspCtx // 保存目标节点对应的上下文
			}
			return true // 继续遍历，寻找更精确的节点
		}

		// 如果节点已经超过了目标行号，则停止遍历
		if getFrom, ok := child.(node.GetFrom); ok {
			if from := getFrom.GetFrom(); from != nil {
				_, _, endLine, _ := from.GetRange()
				// LSP 和内部系统都使用从 0 开始的行号
				targetLine := int(position.Line)

				// 如果当前节点的结束行已经超过了目标行，停止遍历
				if endLine > targetLine {
					return false
				}
			}
		}

		return true // 继续遍历
	})

	if ctx.Err() != nil {
		logrus.Debug("查找定义已取消")
		return nil
	}

	if targetNode == nil {
		logrus.Debug("未找到包含位置的节点")
		return nil
	}

	logrus.Debugf("最终目标节点：%T", targetNode)

	// 根据节点类型查找定义，使用目标节点的上下文
	return findDefinitionFromNode(targetCtx, targetNode)
}

// findDefinitionFromNode 根据节点类型查找定义位置
func findDefinitionFromNode(ctx *LspContext, v data.GetValue) []*defines.Location {
	if v == nil {
		return nil
	}

	switch n := v.(type) {
	case *node.CallExpression:
		// 函数调用，查找函数定义
		logrus.Debugf("CallExpression FunName: %s", n.FunName)
		return findFunctionDefinition(ctx, n.FunName)
	case *node.NewExpression:
		// new 表达式，从类名查找类定义
		return findClassDefinition(ctx, n.ClassName)
	case *node.CallMethod:
		// 方法调用，查找方法定义
		// 注意：CallMethod 的 Method 字段是 data.GetValue 类型，需要进一步处理
		if method, ok := n.Method.(interface{ GetName() string }); ok {
			if loc := findMethodDefinition(ctx, "", method.GetName()); loc != nil {
				return []*defines.Location{loc}
			}
			return nil
		}
		return nil
	case *node.CallObjectMethod:
		// 对象方法调用，查找方法定义（拆分到独立文件中实现）
		return handleCallObjectMethodDefinition(ctx, n)
	case *node.CallStaticMethod:
		// 静态方法调用 ClassName::method()，查找静态方法定义
		return findStaticMethodDefinition(n.Method)
	case *node.CallObjectProperty:
		// 对象属性访问，查找属性定义
		logrus.Debugf("CallObjectProperty: object=%T, property=%s", n.Object, n.Property)
		return findObjectPropertyDefinition(ctx, n.Object, n.Property)
	case *node.VariableExpression:
		// 变量引用，查找变量定义
		if loc := findVariableDefinition(ctx, n.Name); loc != nil {
			return []*defines.Location{loc}
		}
		return nil
	}

	// 对于其他类型的节点，暂时返回 nil
	return nil
}

// pickSmallerNode 返回最合适的节点；优先选择包含光标位置的节点
func pickSmallerNode(a, b data.GetValue) data.GetValue {
	//logrus.Debugf("pickSmallerNode：a=%T，b=%T", a, b)

	if b == nil {
		logrus.Debug("pickSmallerNode：b 为空，返回 a")
		return a
	}
	if a == nil {
		logrus.Debug("pickSmallerNode：a 为空，返回 b")
		return b
	}

	af := getFromOf(a)
	bf := getFromOf(b)
	if af == nil {
		logrus.Debug("pickSmallerNode：af 为空，返回 b")
		return b
	}
	if bf == nil {
		logrus.Debug("pickSmallerNode：bf 为空，返回 a")
		return a
	}

	// 获取两个节点的范围
	slA, scA, elA, ecA := af.GetRange()
	slB, scB, elB, ecB := bf.GetRange()

	//logrus.Debugf("pickSmallerNode：a 范围=(%d,%d,%d,%d)，b 范围=(%d,%d,%d,%d)",
	//	slA, scA, elA, ecA, slB, scB, elB, ecB)

	// 计算两个节点的范围大小（字符数）
	rangeA := (elA-slA+1)*1000 + (ecA - scA + 1)
	rangeB := (elB-slB+1)*1000 + (ecB - scB + 1)

	//logrus.Debugf("pickSmallerNode：rangeA=%d，rangeB=%d", rangeA, rangeB)

	// 优先选择范围更小的节点（更精确），但前提是它们都包含光标位置
	// 如果范围差异不大，选择范围更小的；如果差异很大，选择更合适的
	if rangeB < rangeA && (rangeA-rangeB) < 100 {
		logrus.Debug("pickSmallerNode：rangeB < rangeA 且差异较小，返回 b")
		return b
	}
	if rangeA < rangeB && (rangeB-rangeA) < 100 {
		logrus.Debug("pickSmallerNode：rangeA < rangeB 且差异较小，返回 a")
		return a
	}

	// 如果范围差异很大，选择范围更小的（更精确）
	if rangeB < rangeA {
		logrus.Debug("pickSmallerNode：rangeB 明显更小，返回 b")
		return b
	}
	//logrus.Debug("pickSmallerNode：rangeA <= rangeB，返回 a")
	return a
}

// rangeWeight 估算范围大小，用于比较"更小的包含区间"
func rangeWeight(from data.From) int64 {
	sl, sc, el, ec := from.GetRange()
	lineSpan := el - sl
	charSpan := ec - sc
	if lineSpan < 0 {
		lineSpan = 0
	}
	if charSpan < 0 {
		charSpan = 0
	}
	// 以行跨度为主、列跨度为辅进行排序权重估算
	return int64(lineSpan)*100000 + int64(charSpan)
}

// getFromOf 提取节点的 From 信息
func getFromOf(v data.GetValue) data.From {
	if v == nil {
		return nil
	}
	if gf, ok := v.(node.GetFrom); ok {
		return gf.GetFrom()
	}
	if st, ok := v.(data.GetValue); ok {
		if gf, ok2 := st.(node.GetFrom); ok2 {
			return gf.GetFrom()
		}
	}
	return nil
}

// isPositionInRange 检查位置是否在节点范围内
func isPositionInRange(stmt data.GetValue, position defines.Position) bool {
	// 尝试获取节点的 From 信息
	var from data.From

	// 检查不同类型的节点
	if getFrom, ok := stmt.(node.GetFrom); ok {
		from = getFrom.GetFrom()
	}

	if from == nil {
		return false
	}

	// 直接使用 GetRange 获取位置范围
	startLine, startChar, endLine, endChar := from.GetRange()

	// LSP 和内部系统都使用从 0 开始的行号
	lspLine := int(position.Line)

	// 添加调试信息
	//logrus.Debugf("isPositionInRange：节点=%T，定位位置=(%d,%d)，正在查范围=(%d,%d,%d,%d)",
	//	stmt, lspLine, position.Character, startLine, startChar, endLine, endChar)

	// 检查行号是否在范围内
	if lspLine < startLine || lspLine > endLine {
		return false
	}

	// 如果在起始行，检查字符位置是否在起始字符之后
	if lspLine == startLine {
		if lspLine == endLine {
			// 单行节点：字符位置必须在起始和结束字符之间
			result := int(position.Character) >= startChar && int(position.Character) <= endChar
			//logrus.Debugf("isPositionInRange：单行节点，字符在范围内：%v", result)
			return result
		} else {
			// 多行节点的起始行：字符位置必须在起始字符之后
			result := int(position.Character) >= startChar
			//logrus.Debugf("isPositionInRange：多行起始，字符 >= 起始：%v", result)
			return result
		}
	}

	// 如果在结束行，检查字符位置是否在结束字符之前
	if lspLine == endLine {
		//result := int(position.Character) <= endChar
		//logrus.Debugf("isPositionInRange：结束行，字符 <= 结束：%v", result)
		return true // 简化：只要在结束行就认为在范围内
	}

	// 如果在中间行，肯定在范围内
	return true
}

// findSymbolInExpression 在表达式中查找符号，直接返回节点
func findSymbolInExpression(expr data.GetValue, position defines.Position) data.GetValue {
	if expr == nil {
		return nil
	}

	// 检查位置是否在当前表达式范围内
	if !isPositionInRange(expr, position) {
		return nil
	}

	// 根据表达式类型进行具体处理
	switch e := expr.(type) {
	case *node.CallExpression:
		return findSymbolInCallExpression(e, position)
	case *node.CallMethod:
		return findSymbolInCallMethod(e, position)
	case *node.CallObjectMethod:
		return findSymbolInObjectMethod(e, position)
	case *node.CallObjectProperty:
		return findSymbolInObjectProperty(e, position)
	case *node.CallStaticMethod:
		return findSymbolInStaticMethod(e, position)
	case *node.NewExpression:
		return findSymbolInNewExpression(e, position)
	case *node.VariableExpression:
		return findSymbolInVariableExpression(e, position)
	default:
		// 回退到通用语句处理，继续向下递归
		// 检查位置是否在表达式范围内
		if isPositionInRange(expr, position) || isPositionInLineRange(expr, position) {
			return expr
		}
		return nil
	}
}

// findSymbolInCallExpression 在函数调用表达式中查找符号
func findSymbolInCallExpression(call *node.CallExpression, position defines.Position) data.GetValue {
	if call == nil {
		return nil
	}

	if !isPositionInLineRange(call, position) {
		return nil
	}

	// 先在参数中寻找更精确的命中
	var best data.GetValue
	for _, arg := range call.Args {
		if arg == nil {
			continue
		}
		if st, ok := arg.(data.GetValue); ok {
			if !isPositionInRange(st, position) {
				continue
			}
			candidate := findSymbolInExpression(st, position)
			best = pickSmallerNode(best, candidate)
		} else {
			best = pickSmallerNode(best, arg)
		}
	}

	// 若没有更小的子节点，则返回调用本身
	if best == nil {
		return call
	}
	return best
}

// findSymbolInCallMethod 在方法调用表达式中查找符号
func findSymbolInCallMethod(call *node.CallMethod, position defines.Position) data.GetValue {
	if call == nil {
		return nil
	}

	if !isPositionInLineRange(call, position) {
		return nil
	}

	var best data.GetValue

	// 先检查方法表达式本身
	if call.Method != nil {
		if st, ok := call.Method.(data.GetValue); ok {
			if isPositionInRange(st, position) {
				cand := findSymbolInExpression(st, position)
				best = pickSmallerNode(best, cand)
			}
		} else {
			best = pickSmallerNode(best, call.Method)
		}
	}

	// 再检查参数
	for _, arg := range call.Args {
		if arg == nil {
			continue
		}
		if st, ok := arg.(data.GetValue); ok {
			if !isPositionInRange(st, position) {
				continue
			}
			cand := findSymbolInExpression(st, position)
			best = pickSmallerNode(best, cand)
		} else {
			best = pickSmallerNode(best, arg)
		}
	}

	if best == nil {
		return call
	}
	return best
}

// findSymbolInNewExpression 在 new 表达式中查找符号
func findSymbolInNewExpression(newExpr *node.NewExpression, position defines.Position) data.GetValue {
	if newExpr == nil {
		return nil
	}

	if !isPositionInLineRange(newExpr, position) {
		return nil
	}

	// 如果光标在 new 表达式的范围内，直接返回 newExpr
	// 因为类名是 new 表达式的核心部分
	if isPositionInRange(newExpr, position) {
		return newExpr
	}

	var best data.GetValue
	for _, arg := range newExpr.Arguments {
		if arg == nil {
			continue
		}
		if st, ok := arg.(data.GetValue); ok {
			if !isPositionInRange(st, position) {
				continue
			}
			cand := findSymbolInExpression(st, position)
			best = pickSmallerNode(best, cand)
		} else {
			best = pickSmallerNode(best, arg)
		}
	}

	if best == nil {
		return newExpr
	}
	return best
}

// findSymbolInVariableExpression 在变量表达式中查找符号
func findSymbolInVariableExpression(varExpr *node.VariableExpression, position defines.Position) data.GetValue {
	if varExpr == nil {
		return nil
	}

	return varExpr
}

// 额外补充：对象方法、对象属性、静态方法
func findSymbolInObjectMethod(call *node.CallObjectMethod, position defines.Position) data.GetValue {
	if call == nil || !isPositionInLineRange(call, position) {
		return nil
	}

	var best data.GetValue

	if call.Object != nil {
		if st, ok := call.Object.(data.GetValue); ok {
			if isPositionInRange(st, position) {
				cand := findSymbolInExpression(st, position)
				best = pickSmallerNode(best, cand)
			}
		} else {
			best = pickSmallerNode(best, call.Object)
		}
	}
	for _, arg := range call.Args {
		if arg == nil {
			continue
		}
		if st, ok := arg.(data.GetValue); ok {
			if !isPositionInRange(st, position) {
				continue
			}
			cand := findSymbolInExpression(st, position)
			best = pickSmallerNode(best, cand)
		} else {
			best = pickSmallerNode(best, arg)
		}
	}
	if best == nil {
		return call
	}
	return best
}

func findSymbolInObjectProperty(call *node.CallObjectProperty, position defines.Position) data.GetValue {
	if call == nil || !isPositionInLineRange(call, position) {
		return nil
	}
	var best data.GetValue
	if call.Object != nil {
		if st, ok := call.Object.(data.GetValue); ok {
			if isPositionInRange(st, position) {
				cand := findSymbolInExpression(st, position)
				best = pickSmallerNode(best, cand)
			}
		} else {
			best = pickSmallerNode(best, call.Object)
		}
	}
	if best == nil {
		return call
	}
	return best
}

func findSymbolInStaticMethod(call *node.CallStaticMethod, position defines.Position) data.GetValue {
	if call == nil || !isPositionInLineRange(call, position) {
		return nil
	}
	return call
}

// 仅检查"行"是否命中，忽略列，避免 token.Pos 为末尾列导致的误差
func isPositionInLineRange(stmt data.GetValue, position defines.Position) bool {
	var from data.From
	if getFrom, ok := stmt.(node.GetFrom); ok {
		from = getFrom.GetFrom()
	}
	if from == nil {
		return false
	}
	startLine, _, endLine, _ := from.GetRange()
	lspLine := int(position.Line)

	// 简化：只要在行范围内就认为命中
	result := lspLine >= startLine && lspLine <= endLine
	logrus.Debugf("isPositionInLineRange：节点=%T，位置行=%d，范围行=[%d,%d]，结果=%v", stmt, lspLine, startLine, endLine, result)
	return result
}

// findFunctionDefinition 查找函数定义
func findFunctionDefinition(ctx *LspContext, funcName string) []*defines.Location {
	if globalLspVM == nil {
		return nil
	}

	logrus.Debugf("查找函数定义：%s", funcName)
	if function, exists := globalLspVM.GetFunc(funcName); exists {
		logrus.Debugf("找到函数：%#v，位置：%#v", function, function)
		return []*defines.Location{createLocationFromFunction(function)}
	}

	logrus.Debugf("未找到函数：%s", funcName)
	return nil
}

// findClassDefinition 查找类定义
func findClassDefinition(ctx *LspContext, className string) []*defines.Location {
	if globalLspVM == nil {
		return nil
	}

	if class, exists := globalLspVM.GetClass(className); exists {
		return []*defines.Location{createLocationFromClass(class)}
	}

	return nil
}

// Inference belongs to the document scope, never to executable AST types.
func chackAndSetTypeVariableDefinition(ctx *LspContext, parent, child data.GetValue) {
	if assignment, ok := child.(*node.BinaryAssignVariable); ok && ctx != nil && assignment.Left != nil {
		if inferred := inferTypeFromExpression(assignment.Right); inferred != nil {
			ctx.SetVariableType(assignment.Left.GetName(), inferred)
		}
	}
}

// 尝试推断类型
func getTypes(v data.GetValue) data.Types {
	switch c := v.(type) {
	case *node.NewExpression:
		return data.NewBaseType(c.ClassName)
	case *node.CallObjectMethod:
		classT := getTypes(c.Object)
		switch expr := classT.(type) {
		case data.Class:
			if class, exists := globalLspVM.GetClass(expr.Name); exists {
				if final, ok := class.GetMethod(c.Method); ok {
					if ret, ok := final.(data.GetReturnType); ok && ret.GetReturnType() != nil {
						return ret.GetReturnType()
					}
				}
			}
		}
	case *node.VariableExpression:
		switch cc := data.LegacyType(c.GetType()).(type) {
		case *data.LspTypes:
			for _, types := range cc.Types {
				return types
			}
		default:
			return cc
		}
	}
	return nil
}

// typeKey 为 data.Types 生成稳定且语义化的指纹，用于判重
func typeKey(t data.Types) string {
	t = data.LegacyType(t)
	if t == nil {
		return ""
	}
	switch v := t.(type) {
	case data.Class:
		return "class:" + v.Name
	case data.NullableType:
		return "nullable:" + typeKey(v.BaseType)
	case data.MultipleReturnType:
		// 子类型集合顺序不重要，排序后拼接
		keys := make([]string, 0, len(v.Types))
		for _, sub := range v.Types {
			keys = append(keys, typeKey(sub))
		}
		sort.Strings(keys)
		return "multi:[" + strings.Join(keys, "|") + "]"
	case data.Generic:
		// 泛型顺序重要：按声明顺序拼接
		keys := make([]string, 0, len(v.Types))
		for _, sub := range v.Types {
			keys = append(keys, typeKey(sub))
		}
		return "generic:" + v.Name + "<" + strings.Join(keys, ",") + ">"
	case data.Int, data.Float, data.Bool, data.Object, data.Arrays, data.Callable, data.String:
		return v.String()
	default:
		// 回退到 String()，对未知实现保持可用性
		return t.String()
	}
}

// findVariableDefinition 查找变量定义
func findVariableDefinition(ctx *LspContext, varName string) *defines.Location {
	// 变量定义查找功能暂时简化，返回 nil
	return nil
}

// findMethodDefinition 查找方法定义
func findMethodDefinition(ctx *LspContext, variableName, methodName string) *defines.Location {
	if globalLspVM == nil {
		return nil
	}

	// 如果有变量名，查找变量对应的类
	if variableName != "" {
		if class, exists := globalLspVM.GetClass(variableName); exists {
			if methodLocation := findMethodInClass(class, methodName); methodLocation != nil {
				return methodLocation
			}
		}
	}

	// 如果找不到类，尝试查找同名函数
	if function, exists := globalLspVM.GetFunc(methodName); exists {
		return createLocationFromFunction(function)
	}

	return nil
}

// createLocationFromFunction 从函数定义创建位置信息
func createLocationFromFunction(function data.FuncStmt) *defines.Location {
	// 使用 node.GetFrom 接口获取位置信息
	if fnStmt, ok := function.(node.GetFrom); ok {
		if from := fnStmt.GetFrom(); from != nil {
			startLine, startChar, endLine, endChar := from.ToLSPPosition()
			return &defines.Location{
				URI: filePathToURI(from.GetSource()),
				Range: defines.Range{
					Start: defines.Position{Line: uint32(startLine), Character: uint32(startChar)},
					End:   defines.Position{Line: uint32(endLine), Character: uint32(endChar)},
				},
			}
		}
	}
	return nil
}

// createLocationFromClass 从类定义创建位置信息
func createLocationFromClass(class data.ClassStmt) *defines.Location {
	// 从类节点获取位置信息
	if from := class.GetFrom(); from != nil {
		startLine, startChar, endLine, endChar := from.ToLSPPosition()
		return &defines.Location{
			URI: filePathToURI(from.GetSource()),
			Range: defines.Range{
				Start: defines.Position{Line: uint32(startLine), Character: uint32(startChar)},
				End:   defines.Position{Line: uint32(endLine), Character: uint32(endChar)},
			},
		}
	}
	return nil
}

// getClassNameFromType 从类型信息中获取类名
func getClassNameFromType(typ data.Types) string {
	typ = data.LegacyType(typ)
	switch t := typ.(type) {
	case *data.LspTypes:
		// LspTypes 包含多个类型，尝试从中找到第一个类类型
		for _, innerType := range t.Types {
			if className := getClassNameFromType(innerType); className != "" {
				return className
			}
		}
		return ""
	case data.Class:
		return t.Name
	case data.NullableType:
		// 如果是可空类型，递归获取基础类型的类名
		return getClassNameFromType(t.BaseType)
	default:
		// 对于其他类型，尝试使用 String() 方法
		typeStr := typ.String()
		// 如果不是基础类型，可能是类名
		if !data.ISBaseType(typeStr) {
			return typeStr
		}
		return ""
	}
}

// findMethodInClass 在类中查找方法
func findMethodInClass(class data.ClassStmt, methodName string) *defines.Location {
	// 尝试在类中查找指定名称的方法；若找不到方法，则退回类定义（旧行为）
	if method, exists := class.GetMethod(methodName); exists {
		if methodWithFrom, ok := method.(node.GetFrom); ok {
			if from := methodWithFrom.GetFrom(); from != nil {
				startLine, startChar, endLine, endChar := from.ToLSPPosition()
				return &defines.Location{
					URI: filePathToURI(from.GetSource()),
					Range: defines.Range{
						Start: defines.Position{Line: uint32(startLine), Character: uint32(startChar)},
						End:   defines.Position{Line: uint32(endLine), Character: uint32(endChar)},
					},
				}
			}
		}
	}

	// 如果找不到方法或方法没有位置信息，返回类定义的位置
	if from := class.GetFrom(); from != nil {
		startLine, startChar, endLine, endChar := from.ToLSPPosition()
		return &defines.Location{
			URI: filePathToURI(from.GetSource()),
			Range: defines.Range{
				Start: defines.Position{Line: uint32(startLine), Character: uint32(startChar)},
				End:   defines.Position{Line: uint32(endLine), Character: uint32(endChar)},
			},
		}
	}
	return nil
}

// findMethodInClassOnlyMethod 只返回方法本身的位置；找不到方法时返回 nil，不退回类定义。
// 主要用于全局兜底扫描，避免因为同名方法随机跳到某个类上。
func findMethodInClassOnlyMethod(class data.ClassStmt, methodName string) *defines.Location {
	// 先查实例方法
	if method, exists := class.GetMethod(methodName); exists {
		if methodWithFrom, ok := method.(node.GetFrom); ok {
			if from := methodWithFrom.GetFrom(); from != nil {
				startLine, startChar, endLine, endChar := from.ToLSPPosition()
				return &defines.Location{
					URI: filePathToURI(from.GetSource()),
					Range: defines.Range{
						Start: defines.Position{Line: uint32(startLine), Character: uint32(startChar)},
						End:   defines.Position{Line: uint32(endLine), Character: uint32(endChar)},
					},
				}
			}
		}
	}

	// 再查静态方法：类实现了 data.GetStaticMethod 接口时才有效
	if getter, ok := class.(data.GetStaticMethod); ok {
		if method, exists := getter.GetStaticMethod(methodName); exists {
			if methodWithFrom, ok := method.(node.GetFrom); ok {
				if from := methodWithFrom.GetFrom(); from != nil {
					startLine, startChar, endLine, endChar := from.ToLSPPosition()
					return &defines.Location{
						URI: filePathToURI(from.GetSource()),
						Range: defines.Range{
							Start: defines.Position{Line: uint32(startLine), Character: uint32(startChar)},
							End:   defines.Position{Line: uint32(endLine), Character: uint32(endChar)},
						},
					}
				}
			}
		}
	}

	return nil
}

// findStaticMethodDefinition 查找静态方法定义（ClassName::method() 形式）。
// 目前由于 AST 中未直接暴露类名，这里采用“全局按方法名扫描”的策略，
// 只返回真正的方法定义（包括静态方法），不退回类定义。
func findStaticMethodDefinition(methodName string) []*defines.Location {
	if globalLspVM == nil {
		return nil
	}

	var locs []*defines.Location
	allClasses := globalLspVM.GetAllClasses()
	for _, classStmt := range allClasses {
		if methodLoc := findMethodInClassOnlyMethod(classStmt, methodName); methodLoc != nil {
			locs = append(locs, methodLoc)
		}
	}

	if len(locs) == 0 {
		return nil
	}
	return locs
}

// findObjectPropertyDefinition 查找对象属性定义
func findObjectPropertyDefinition(ctx *LspContext, object data.GetValue, propertyName string) []*defines.Location {
	if globalLspVM == nil {
		return nil
	}

	// 尝试从对象中获取类型信息
	// 如果对象是变量表达式，尝试从变量类型查找对应的类
	if varExpr, ok := object.(*node.VariableExpression); ok {
		// 首先尝试从变量节点的类型信息获取
		if varExpr.Type != data.TypeInvalid {
			// 从类型信息中获取类名
			switch t := data.LegacyType(varExpr.GetType()).(type) {
			case *data.LspTypes:
				var ret []*defines.Location
				for _, tt := range t.Types {
					if className := getClassNameFromType(tt); className != "" {
						// 根据类名查找类定义
						if class, exists := globalLspVM.GetClass(className); exists {
							if propertyLocation := findPropertyInClass(class, propertyName); propertyLocation != nil {
								ret = append(ret, propertyLocation)
							}
						}
					}
				}
				logrus.Debugf("从类型信息中获取类名：%v", ret)
				return ret
			default:
				if className := getClassNameFromType(varExpr.Type); className != "" {
					// 根据类名查找类定义
					if class, exists := globalLspVM.GetClass(className); exists {
						if propertyLocation := findPropertyInClass(class, propertyName); propertyLocation != nil {
							return []*defines.Location{propertyLocation}
						}
					}
				}
			}
		}

		// 如果变量节点没有类型信息，尝试从上下文获取
		if ctx != nil {
			varType := ctx.GetVariableType(varExpr.Name)
			if varType != nil {
				logrus.Debugf("从上下文找到变量类型：%s -> %v", varExpr.Name, varType)
				if className := getClassNameFromType(varType); className != "" {
					logrus.Debugf("提取类名：%s", className)
					// 根据类名查找类定义
					if class, exists := globalLspVM.GetClass(className); exists {
						if propertyLocation := findPropertyInClass(class, propertyName); propertyLocation != nil {
							return []*defines.Location{propertyLocation}
						}
					}
				}
			} else {
				logrus.Debugf("在上下文中未找到变量类型：%s", varExpr.Name)
			}
		}
	}

	// 如果对象是 this 表达式，尝试查找当前类的属性
	if _, ok := object.(*node.This); ok {
		// 从上下文获取当前类名
		if ctx != nil {
			currentClassName := getCurrentClassNameFromContext(ctx)
			if currentClassName != "" {
				logrus.Debugf("从上下文找到当前类名：%s", currentClassName)
				if class, exists := globalLspVM.GetClass(currentClassName); exists {
					if propertyLocation := findPropertyInClass(class, propertyName); propertyLocation != nil {
						logrus.Debugf("在类 %s 中找到属性 %s", currentClassName, propertyName)
						return []*defines.Location{propertyLocation}
					} else {
						logrus.Debugf("在类 %s 中未找到属性 %s", currentClassName, propertyName)
					}
				} else {
					logrus.Debugf("未找到类定义：%s", currentClassName)
				}
			} else {
				logrus.Debugf("无法从上下文获取当前类名")
			}
		}
	}

	return nil
}

// getCurrentClassNameFromContext 从上下文中获取当前类名
func getCurrentClassNameFromContext(ctx *LspContext) string {
	if ctx == nil {
		return ""
	}

	// 从作用域栈中查找包含 "class:" 前缀的作用域
	for i := len(ctx.scopeStack) - 1; i >= 0; i-- {
		scope := ctx.scopeStack[i]
		if strings.HasPrefix(scope, "class:") {
			className := strings.TrimPrefix(scope, "class:")
			return className
		}
	}

	// 如果作用域栈中没有，尝试从 scopeName 获取
	if ctx.scopeName != "" && strings.HasPrefix(ctx.scopeName, "class:") {
		className := strings.TrimPrefix(ctx.scopeName, "class:")
		return className
	}

	// 递归查找父上下文
	if ctx.parent != nil {
		return getCurrentClassNameFromContext(ctx.parent)
	}

	return ""
}

// findPropertyInClass 在类中查找属性
func findPropertyInClass(class data.ClassStmt, propertyName string) *defines.Location {
	// 尝试在类中查找指定名称的属性
	if property, exists := class.GetProperty(propertyName); exists {
		// 如果属性有位置信息，返回属性的位置
		if propertyWithFrom, ok := property.(node.GetFrom); ok {
			if from := propertyWithFrom.GetFrom(); from != nil {
				startLine, startChar, endLine, endChar := from.ToLSPPosition()
				source := from.GetSource()
				// 检查是否是 placeholder，如果是则返回 nil
				if source == "" || strings.Contains(source, "placeholder") {
					logrus.Debugf("属性 %s 的位置信息无效（placeholder）", propertyName)
					return nil
				}
				return &defines.Location{
					URI: filePathToURI(source),
					Range: defines.Range{
						Start: defines.Position{Line: uint32(startLine), Character: uint32(startChar)},
						End:   defines.Position{Line: uint32(endLine), Character: uint32(endChar)},
					},
				}
			}
		}
	}

	// 如果找不到属性，返回 nil（不返回类定义的位置，因为这不是属性定义）
	logrus.Debugf("在类中未找到属性：%s", propertyName)
	return nil
}
