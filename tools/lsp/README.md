# Origami LSP（analysis-first）

`zy-lsp` 默认走 **LSP 侧声明索引**：`lexer.Tokenize` + 花括号感知声明扫描，**不**在编辑路径调用执行向解析器，避免挂死，且**不改动** `lexer`/`parser`/`node` 运行时热路径。

## 架构约束（含性能硬约束）

1. **语言运行时隔离**：分析、索引、诊断、补全等逻辑仅在 `tools/lsp`（含 `analysis`）内实现；**不**为 LSP 修改 `lexer`、`parser`、`node`、`runtime` 等正常执行路径。
2. **共享热路径零税**：不在词法/语法/执行热循环中增加 LSP 分支、额外状态、锁或回调。LSP 仅调用现有的 `lexer.Tokenize` 等公开 API，成本留在 LSP 进程内。
3. `LspVM.GetOrLoad*` **禁止**递归 `parseFile`；编辑路径**不**调用执行向解析器；遗留 AST 路径仅在文档仍持有 AST 时启用。
4. `didChange` 防抖索引；诊断与符号解析基于索引 + 轻量词法检查。

确认方式：`git diff main -- lexer parser node runtime` 应为空；验收以 `go test ./analysis ./...`（LSP 模块）为主，语言侧回归不在本 PR 范围内除非误触运行时目录。

```
Overlay → Debounced ScanSource → Index → Hover / Definition / References / …
```

## 构建与测试

```bash
cd tools/lsp
go test ./analysis ./...
go build -o zy-lsp .
```

## 已实现的 LSP 能力

| 方法 | 说明 |
|------|------|
| `textDocument/completion` | 索引类型/函数；`use` 别名；`->`/`::` 成员（含 `$this`、变量 `new` 推断） |
| `textDocument/hover` | 索引符号 + 上下文解析（命名空间 / use / 成员） |
| `textDocument/definition` | 同上 |
| `textDocument/references` | 工作区文本匹配 + 声明项 |
| `textDocument/signatureHelp` | 扫描到的函数/方法参数签名（`(` 触发） |
| `textDocument/rename` / `prepareRename` | 基于 references 的文本重命名 |
| `textDocument/documentSymbol` | 索引大纲 |
| `textDocument/documentHighlight` | 当前文件同名标识符高亮 |
| `textDocument/foldingRange` | 花括号折叠 |
| `workspace/symbol` | 索引模糊搜索 |
| `textDocument/publishDiagnostics` | 括号不平衡等词法问题 + 可索引校验的未定义类型引用 |
| `textDocument/didSave` | 立即重索引 |
| `workspace/didChangeWatchedFiles` | 增删改文件时更新索引 |
| `textDocument/didClose` | 关闭后从磁盘重同步索引（纯缓冲文件则从索引移除） |

## 尚未实现 / 局限

- 无执行语义级类型检查、控制流与完整 PHP 类型推断。
- 重命名 / 引用为标识符文本匹配，不区分不同作用域同名符号。
- 位置列为字节偏移，非 UTF-16（多数 PHP ASCII 场景可接受）。
- 未实现：`textDocument/codeAction`、`semanticTokens`、`inlayHints`、`callHierarchy` 等。
- 标准库 PHP 内置函数未单独索引（仅工作区扫描符号）。

## OpenIDEA 联调

```bash
cd tools/lsp
OPENIDEA_ROOT=/path/to/openidea go test -count=1 -run TestOpenIDEASmoke -v .
go build -o zy-lsp .
```