# Origami LSP（analysis-first）

`zy-lsp` 1.1 起默认走 **LSP 侧声明索引**，避免在编辑路径上调用执行向递归下降解析器（及其注解 `GetValue` / 递归 `GetOrLoad`），防止分析挂死，且**不改动** `lexer`/`parser`/`node` 运行时热路径。

## 架构约束

1. 语言进程 `LoadAndRun` 性能不受 LSP 改造影响（不在共享 parser 热循环加 `InLSP` 税）。
2. 编辑 / 工作区索引使用 `analysis` 包：`lexer.Tokenize` + 花括号感知声明扫描。
3. `LspVM.GetOrLoad*` **禁止**递归 `parseFile`；缺符号返回占位。
4. `didChange` 防抖索引；不在请求回调里双次全量 exec-parse。

```
Overlay → Debounced ScanSource → Index → Hover / Definition / Symbols / Completion
```

## 构建

```bash
cd tools/lsp
go test ./analysis ./...
go build -o zy-lsp .
```

## 运行

```bash
./zy-lsp                          # stdio
./zy-lsp -protocol tcp -port 8800
./zy-lsp -scan-dir /path/to/project
```

## 能力

| 功能 | 实现 |
|------|------|
| Hover | 声明索引（真实 FQN/种类，无占位折纸文案） |
| Definition | 索引优先 |
| DocumentSymbol | 索引 |
| Completion | 索引中的类型/函数/方法 |
| Diagnostics | 轻量分析提示（不做执行解析语义检查） |

遗留 AST 补全/定义路径仅在文档仍持有 AST 时启用；默认编辑路径 AST 为 `nil`。

## OpenIDEA 联调

[OpenIDEA](https://github.com/l0ng-ai/openidea) 通过 `languages/php.toml` 的 `command` + `args` 用 **stdio JSON-RPC** 拉起语言服务器（与 intelephense 相同）。

```bash
cd tools/lsp
go test ./analysis/ .
OPENIDEA_ROOT=/path/to/openidea go test -count=1 -run TestOpenIDEASmoke -v .
go build -o zy-lsp .
# 放到 PATH 后，把 openidea/php-origami.toml 中的 [[language-servers]] 合并进 OpenIDEA 的 languages/php.toml
```

冒烟覆盖：索引 `fixtures/php-app`、`initialize` / `didOpen` / hover / definition / documentSymbol / completion。
