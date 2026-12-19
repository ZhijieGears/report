# report

报表排成 PDF。`renderReport` 按一份报表定义与数据的行排带区报表（标题、页眉页脚、每页重复的列头、多层分组的组头组尾与合计、明细、汇总、第 N 页共 M 页）或列来自数据的交叉表；`renderOverprint` 按预印纸的坐标（毫米）写字段，用来套打发票、支票、运单。定义是数据：值只有数据的字段、固定的文字、一组固定的合计（sum、count、avg、min、max，可按报表、分组、页、累计）与页码页数，没有表达式；要算的事先算好放进数据。错误分两类（`retryable`）：定义或数据不合（`report.invalid_definition`、`report.invalid_data`，带 JSON Pointer）、超过限额（`report.too_large`）永远不会成；时间预算用完（`gear.timeout`）可以重试。

- 契约：[`contract/openapi.yaml`](contract/openapi.yaml)；清单：[`gear.yaml`](gear.yaml)。改了契约后跑 `go generate ./gen/...`，再 `go mod tidy`：骨架没有操作，`gen/` 不引用 `github.com/go-faster/errors` 与 `github.com/go-faster/jx`，它们在 `go.mod` 里是 `// indirect`；第一个操作生成后 `gen/` 直接引用它们，`go mod tidy` 把它们改成直接依赖，不提交这一步 gearcheck 的整洁检查就失败。
- 各语言的实现都要通过的用例：`tests/cases/<操作>.json`，一个操作一个文件（`operation`、`cases`）。每个用例是一批里的一项：`params` 是整批共用的参数，`gear_test.go` 的 `batch` 写明哪几个字段组成请求里的一项（`a_text:a` 把用例的 `a_text` 放进那一项的 `a`，用例里没有的字段不放进那一项；只写一个不带 `:` 的字段时，那一项就是这个字段的值本身），其余字段是这一项的结果；`batch` 的字段为空时，用例的 `request` 是整个请求，其余字段是整个响应。`note` 是用例的说明，不参与比较。用例里的数读成 `json.Number`，保留原文（`1.10` 不变成 `1.1`）原样发出；结果与用例按数值精确比、不按写法（`1.1` 等于 `1.10`，超出 float64 精度的整数也分得开）；结果只能近似时（浮点计算、迭代求解），期望的对象里写 `tolerance`（相对容差，一个数），这个对象自己那一层两边都是数的字段（JSON 数，或两边都是写成数的字符串）在 |实际−期望| ≤ 容差×|期望| 时算相等，嵌套的对象照样精确比，结果里出现 `tolerance` 算不等——读与比只在 `internal/casejson`，`gear_test.go` 与 `bench/` 都用它。同一组 `params` 的用例合成一批发出，超过契约里那个字段的 `maxItems` 时分成几批。
- Go：`github.com/ZhijieGears/report`；`report.New(数据目录, 配置)` 实现生成的 `gen.Handler`，`Open`、`Handler`、`Manifest` 与 `New` 的签名每个 Gear 都一样（没有数据的也收数据目录、不用它；gearcheck 核对），launchpad 在进程内直接调，远程调用用 `gen.Client`，签名相同。操作的错误响应引用契约里的 `#/components/responses/Problem`，`Gear.NewError` 用 `gearkit.ProblemFor` 填它。
- 单独运行：`gear-report serve --socket PATH` 或 `--port N`，有数据时加 `--data DIR`，有模型时加 `--models DIR`，配置用 `--config FILE`；`/healthz`、`/manifest` 与 `Gear-Timeout` 头来自 [gearkit](https://github.com/ZhijieGears/gearkit)。
- 每个期望值写明出处（launchpad `gears/README.md` 2.4 节）：每个用例的 `source` 是外部出处的网址（`https://…`：法规或官方的例题、官方计算器的输出、标准的测试向量），或 `reference`（`tests/make/` 的参照实现算出、或 `tests/sources/` 下存的参照输出，两者至少有一个）；实现回显的字段（例如所用规则的版本）列在文件的 `echo` 里，不参与比较；结果里嵌套的字段写成路径（`symbols.position`，经过列表时对每一项）。`TestCaseSources` 查每个用例都写了。
- `tests/make/`：程序生成的用例的生成器与参照实现，一个 Go 的 `main` 包：`go run ./tests/make <目录>` 把它生成的文件按在 `tests/` 下的相对路径（`cases/<操作>.json`、`sources/…`）写进那个目录；`TestGeneratedCasesAreCurrent` 重新生成、逐字节比提交的文件，CI 里随测试一起跑；它不能导入被测的实现（模块里只许 `internal/casejson`），否则写进去的是实现回显。改了生成器后跑 `go run ./tests/make tests` 再提交。没有 `tests/make/` 时这项不跑。
- 加载单位（数据包、原始文件、模型与从代码或数据建出来的东西）在 `New` 里登记进 `gearkit.Units`，默认启动时加载，配置的 `lazy` 改成第一次用到时（只由项目选）。测试在启动时加载的方式下跑全部用例；懒加载只验证两件事（launchpad `gears/README.md` 2.5 节）：`gear_test.go` 的 `unitCase` 给每个单位指定一条用到它的用例（文件与 `note`），`TestLazyUnitsLoadOnFirstUse` 在全懒的 Gear 上跑它，再让 8 个请求同时第一次用到它；CI 带 `-race`（`ci.yml` 的 `race: true`）。数据包与原始文件的构建程序在 `data/`：`go run ./data/build`（用法见 gearkit 的 README）。
- 测试用发布了的数据包，不在每次运行时重建数据或重新生成表：要从代码或来源建出来的，缓存在临时目录之外、以输入的哈希为键；生成的文件是不是最新的，只在 `TestGeneratedCasesAreCurrent` 里比一次（calendar 的整套测试由此从 28.9 s 降到 1.8 s）。

功能目录分给这个 Gear 的功能：

- 报表排版：分组、小计、分页重复表头、交叉表
- 套打：按预印纸坐标输出

每个功能做到了哪一步、依据哪些标准与法规、五类候选找到了什么、比过哪些、选了哪个：[`candidates.yaml`](candidates.yaml)（写法见 devkit 的 README）。


## 操作

| 操作 | 路径 | 做什么 |
| --- | --- | --- |
| `renderReport` | `/report` | 报表定义加数据（列与行，单元格都是文字：数是十进制写法，日期 `YYYY-MM-DD`，图片是 base64）排成 PDF；回答 PDF、页数与警告（`missing_glyph`、`text_clipped`、`barcode`、`image`，取值会增多） |
| `renderOverprint` | `/overprint` | 表单（字段的框，毫米）、打印机的校准偏移与几张单子的值，一张一页；回答 PDF 与每个字段排成的字号、行与是否截断 |

## 怎样排

- **流式、内存有界**：行一条条经过（`ops.Rows`，契约里的行之外也能接别的来源）。每个带区实例排成一块，分页器只扣住一串要在一起的块（组头与前几行、末几行与组尾、保持在一起的组），至多一页；更长的就照来照放。每页写完就把内容流交给输出（`internal/pdf`），只留下页对象的编号。`TestBoundedMemory`：两万行（508 页）与十万行（2539 页）的 Go 存活堆一样大（15.5 MB 与 18 MB）；排版模块的线性内存在 Go 堆之外，随用到的字体长，不随行数长。
- **后来才知道的值**：页数、组头里的组合计、标题与页眉里的报表合计、页眉里的本页合计画成表单 XObject（ISO 32000-1 8.10），页面现在就引用它，值知道了再写出它的内容；这样的文字不能撑高带区，放不下就截。
- **分页规则**：带区不跨页；放不下就换页；`keep_together` 的组放得下一页就不拆；`orphans` 行之内不让组头独自留在页脚，`widows` 行之内不让组的最后几行独自到新页；`new_page` 每组从新页起；`repeat_header` 的组头在续页的顶上重画。规则写在契约里，`tests/make` 照它独立算出期望的每一页。
- **同样的请求，同样的字节**：不写日期；文件标识是内容的 SHA-256；字体子集的标签由字形算出；压缩用 Go 1.27.5 的 zlib，默认级别（比最高级别快 13%、文件大 1.2%），一个压缩器对每个流 `Reset` 重用（每个流新建一个要清约 1 MB 的表，曾占长报表十分之一的 CPU）。
- **数与日期**：数、百分数、金额按 CLDR 48（`internal/numfmt`，由 cldr-json 48.0.0 生成的常量表，银行家舍入）；日期交给 calendar 这个 Gear 的 `formatDateText`（`needs`），一件事只在一处做。条码交给 barcode 这个 Gear 编码（`encodeLinear`、`encodeMatrix`），这里把模块画成矢量矩形。图表由调用方先用 chart 这个 Gear 画成 PNG，作为 `images` 里的一张图交来。
- **限额**（不可信的定义与数据）：20 万行、1 万页、8 层分组、每格 1 万个字符、交叉表 1000 列与 100 万格、每张图 2500 万像素；时间预算每 256 行查一次。

## 排版层：`typeset`

`typeset` 是给 report、pdf、chart、printcmd 共用的排版，先放在这里，不带报表的任何类型，可以整个搬成共用库。整形与东南亚文字的断行在一个 WebAssembly 模块里（`typeset.wasm`，原始文件，源码 [`data/typeset`](data/typeset)，`build.sh` 离线可重现地编，2.2 MB），经 gearkit 的 `wasmpool` 调，`typeset.Engine` 管实例（Gear 里至多四个）：

- **字体**：自己读 sfnt 的表（cmap 格式 12 与 4、name、hhea 或 OS/2 的 USE_TYPO_METRICS、OS/2 的粗斜体），字体集合按顺序回退：字体缺的字取集合里第一个有它、字重与斜体相同的字体。字体的字节在每个实例里第一次用到时拷进模块一份。
- **整形**：harfrust 0.16.2（HarfBuzz 项目的 Rust 移植），文字按 ICU4X 2.4 的 Script 属性分段（Common、Inherited 随前一段）。随 Gear 的字体上 17 段文字与 HarfBuzz 15.0.0 逐个字形相同（编号、簇、步进、偏移），HarfBuzz 测试集的 aots 与 text-rendering-tests 372 条全过。
- **双向**：UAX 9 用 [`typeset/internal/bidi`](typeset/internal/bidi)，是 go-text 的 bidi 拷贝，补上逐字的嵌入层级（原包的游程只带方向的奇偶，嵌套三层以上显示顺序错），类别表由 `go generate` 从 UCD 18.0 生成（`gen/` 按 SHA-256 核对下载的文件）；按段落分隔符分段。Unicode 18.0 的 BidiTest 与 BidiCharacterTest 全过。
- **断行**：UAX 14 的规则用 go-text v0.3.5 的 segmenter（Unicode 17.0 的规则）；SA 类（泰文、老挝文、高棉文、缅甸文等）的一串字符交给 ICU4X 2.4 的词典。Unicode 18.0 的 LineBreakTest 有 30 行、GraphemeBreakTest 有 10 行与 17.0 的规则不同（表意空格在 GL 前、软连字符 HH、东亚的组合符号、GB9c 扩到更多的连接符），列在 [`typeset/testdata/unicode/known-differences.txt`](typeset/testdata/unicode/known-differences.txt)，测试守着只有这些不同。ICU4X 自己的 UAX 14 规则在默认选项下与 18.0 的测试有 330 行不同，所以只用它的词典。整词放不下时在字素簇处断。
- **子集**：TrueType 的子集保留原字形编号（ISO 32000-1 9.7.4.2 的 CIDToGIDMap Identity），页面在子集切出之前就能写；CFF 轮廓的字体报错。

## 字体

九个原始文件，都是 OFL-1.1，许可证随包，各是一个加载单位；`fonts` 单位把它们排成一个集合，回退的顺序是 Liberation（拉丁、希腊、西里尔）、Noto Sans SC、Arabic、Hebrew、Thai、Devanagari、Lao、Khmer、Myanmar：

| 原始文件 | 内容 | 与别的 Gear |
| --- | --- | --- |
| `liberation` | Liberation Sans、Serif、Mono 2.1.5，四种字形 | 与 chart、pdf 的同名文件逐字节相同 |
| `noto-sans-sc` | Noto Sans SC 2.004 在字重 400 的静态实例（TrueType） | 与 pdf 的同名文件逐字节相同 |
| `noto-sans-arabic`、`noto-sans-hebrew` | Noto Sans Arabic 2.013、Hebrew 3.001，常规与粗体 | 与 chart 的同名文件逐字节相同 |
| `noto-sans-thai`、`noto-sans-devanagari` | Noto Sans Thai 2.002、Devanagari 2.007，常规与粗体 | 新的 |
| `noto-sans-lao`、`noto-sans-khmer`、`noto-sans-myanmar` | Noto Sans Lao 2.003、Khmer 2.004、Myanmar 2.107，常规与粗体：断行按词典的三种 SA 文字也画得出 | 新的 |

`sans-serif`、`serif`、`monospace` 对应 Liberation 的三族。中文没有粗体（Noto Sans SC 只带字重 400）。没有字体的字（表情符号，以及孟加拉文、泰米尔文、韩文、埃塞俄比亚文等还没有字体的文字）画成缺字框，报 `missing_glyph`。字体由 `typeset` 自己读表，只留 cmap 的区间与度量，字节仍在数据包的内存映射里。

第十个原始文件 `typeset` 是排版模块 `typeset.wasm`（harfrust 0.16.2、ICU4X 2.4.0，MIT、Apache-2.0、Unicode-3.0），`typeset` 单位把它编译好。

## 用例怎样核对

- `tests/cases/` 的期望值由 [`tests/make`](tests/make) 照契约的规则写出：每页读回的文字（pdftotext 按行分组，测试里才用）、页数、警告、套打的字号与行；分页由那里独立写的参照算出，字宽取字体的步进（Liberation Mono 每字 1229/2048 em，Noto Sans SC 的表意字 1 em）。
- **差分参照**：Typst 0.15.1 照 [`tests/sources/typst/grouped.typ`](tests/sources/typst/grouped.typ) 排同一份分组报表，页数、每页的词与次序相同，每个词的左边在 0.5 pt 内、基线在 1 pt 内（`TestMatchesTypst`）；ICU 78.3 写的 5922 个数（[`tests/sources/icu/numbers.json`](tests/sources/icu/numbers.json)，只有 fr-CH 的分组符号照 CLDR）；HarfBuzz 15.0.0 的整形（[`tests/sources/harfbuzz/bundled.json`](tests/sources/harfbuzz/bundled.json)）；ICU4C 78.3 在《世界人权宣言》泰、老挝、高棉、缅甸文里的词界（[`tests/sources/icu/sa.json`](tests/sources/icu/sa.json)，原文在 `tests/sources/icu/udhr`，来自 UDHR in XML 项目）：每种文字两边的断行点各有 97% 以上相同（实测 97.8% 到 99.1%，`TestSABreaksAgreeWithICU4C`），泰文的一句在窄栏里只在词界换行（`TestThaiWrapsBetweenWords`）。
- **Unicode 的测试文件**：18.0.0 的 LineBreakTest、GraphemeBreakTest、BidiTest、BidiCharacterTest（压缩后放在 `typeset/testdata/unicode`，Unicode 许可证随附）。
- **行为**：同样的请求同样的字节、十万行的内存有界、时间预算用完回 `gear.timeout`、恶意与错误的定义和数据（多出的单元格、不合格式的数、超过页数与交叉表的列）、套打的位置按毫米核对（`TestOverprintPositionsInMillimetres`）、预览的底图照打印画时不出现、照屏幕画时出现（`TestPreviewBackgroundIsNotPrinted`，Ghostscript 的 `-dPrinted`；CI 装 `ghostscript` 与 `poppler-utils`）。

## 候选与选择

用 devkit 的 `gearbench` 量（用法与 `bench/` 的约定见 devkit 的 README），原始输出在 `bench/results/`；报“可以测了”之前跑 `gearbench -check <部分名>…`。`bench/` 的分工：

- `bench/cases`：每个部分的用例，`Sources[<部分名>] = cases.Source{…}`：`File` 是 `tests/cases/` 下的文件，`Select` 从中挑；要靠程序生成的（太大不便提交，或由参数造出来）写 `Generate`，接在选出的之后，只用生成的时不写 `File`。
- `bench/adapt/<候选>`：每个候选怎样调，`Prepare(用例) 输入` 与 `Run(输入) 结果`。把用例变成候选要的输入（编码、组请求、建对象）都放在 `Prepare` 里：每个用例只做一次、在计时之外，计时的只有 `Run`；不要在 `Run` 里再按用例内容找缓存。
- `bench/compare/parts.go`：每个部分的 `Part`，列出候选（`Name`、`Footprint`、它的 `Prepare` 与 `Run`；没通过适配、不计时的候选不写 `Footprint`，只跑正确性测试，`bench/list` 照样列出它、程序名留空）；结果不能按 JSON 原样比的（像素、有损编码）写 `Check`，代替原样比较。
- `bench/footprint/<程序>/main.go`：只有一行 `measure.Run(<部分名>, <候选>.Prepare, <候选>.Run)`，`baseline` 是 `measure.Run("", nil, nil)`。`measure` 带着每个程序共有的部分（Gear 的 `gen`、读用例），所以 `baseline` 不会比候选重；测试守着每个程序都从 `measure` 起。
- `bench/load`：量加载（`gearbench -load`）：装上已发布的数据包，项目提供的表（`gear.yaml` 的 `provided`）从 `tests/data/<表>.csv` 的样例行建出来。
- 别的语言按原生方式量的候选列在 `bench/native.yaml`：harfrust（`bench/harfrust-native`）、subsetter（`bench/subsetter-native`，用例由 `go run ./cases/dump subset` 交给它）、ICU4X 的断行（`bench/icu4x-native`），都是 Rust，`run.sh` 用 `bench/fonts.sh` 从 gearkit 的缓存解出同样的字体。
- `bench/typst-scale`：Typst 当引擎时的内存，`gen.py` 写出与 `TestBoundedMemory` 一样的行的标记，`run.sh` 量各个行数的页数、时间与峰值 RSS。

结论（每个候选的适配、读数与理由在 `candidates.yaml`，各部分都已选定；读数见 `bench/results/2026-12-19-fb86b15/`（shaping 与 lines 改后重测的在 `bench/results/2026-12-19-0b278fe/`），性能电源模式，两轮的中位数）：

- banded、crosstab、overprint、numbers：自己写的，只有它通过适配，不测。别的报表引擎要么许可不能用（JasperReports、BIRT，JasperReports 当模型的参照）、要么要另起 JVM、.NET 或 Node.js 的服务、要么整份文档在内存里排（Typst 实测每页约 0.88 MB，五万行 1.79 GB；ReportLab、WeasyPrint、maroto），过不了有界内存的用例；Go 的 PDF 库（gopdf、fpdf、maroto）不整形。ferroreport 1.8.0 最接近：流式、harfrust 整形、第 N 页共 M 页、确定的输出，原生十万行 0.48 秒、13.7 MB；但泰文等不用词典断行，把词拆开，过不了适配。写 PDF 的低层（baseline-pdf、seehuhn go-pdf、tdewolff/canvas）不替换 `internal/pdf`：剖析里 `internal/pdf` 不含压缩约占 13% 的 CPU，大头是拼内容流，换了也要自己拼。
- shaping：选 harfrust，以 WebAssembly 交付（自己写的一行）。只有它与 HarfBuzz 逐个字形相同；go-text（5.4 µs）15/17、textshape（119 µs）16/17 有缺陷。读数 8.0 µs 对原生 4.4 µs（缓存形状计划之前 18.0 µs），剖析一次调用：进出模块与拷贝约占 7%，其余是模块里的整形，其中每次重建形状计划约 10 µs，按字体缓存计划后省掉了。成批调用省不下多少，不做。
- lines：选自己写的：go-text 的 UAX 14 规则，加 ICU4X 的词典（WebAssembly）断 SA 文字，231/244，与 ICU4X 原生同样多；go-text 单独 0/244。读数 46 µs 对原生 10.4 µs（原先每串 SA 字符一次调用时 58 µs，现在一段一次）；其余是模块里的词典本身。不移植成纯 Go：只有这四种文字的段落调用它。
- subset：选自己写的（244 µs，保留原编号，页面在子集切出之前就能写）；subsetter 原生 195 µs 快两成，但要编进模块、拷进拷出整个字体，又重新编号，不值；textshape 1.10 ms、tdewolff/font 1.21 ms、seehuhn sfnt 5.5 ms 更慢。
- 加载：全部单位 597 ms，其中 `typeset.wasm` 编译 372 ms（部署时 `GEAR_WASM_CACHE` 让它变成读缓存），barcode 236 ms。

## 共用库

`typeset` 在 v0.1.0 留在 report 里。等第二个 Gear 要用它时（printcmd 的从右到左文字，或 pdf），再建共用库 `typeset`（一个仓库，Go 模块，连同 `data/typeset` 的模块源码与它的原始文件），让两个使用者一起定它的接口。它现在依赖 gearkit 的 `wasmpool`、go-text/typesetting 的 segmenter 与标准库，不知道报表与 PDF；用它的 Gear 在自己的 `gear.yaml` 里列同一个 `typeset.wasm`。各个 Gear 能从它得到的：

- **pdf**：盖章、表单的值、大字版与 PDF/A 转换里的文字改由它排，阿拉伯文、希伯来文、天城文、泰文得到整形与双向排序（现在 pdf 只按 cmap 一字一形）；它自己的 TrueType 子集（只收 glyf，重新编号）换成这里保留编号的那一个，可以流式写；ActualText 的写法一起搬。
- **chart**：现在用 okage（usvg 的移植）量与画文字，按 vl-convert 的结果核对，换不换要比画出的图；可以先只把字体集合与回退规则统一。
- **printcmd**：阿拉伯文、希伯来文先经 `Layout` 排成显示顺序与连写的字形，再交给打印机。

## 已知的差距

- 孟加拉文、泰米尔文、韩文、埃塞俄比亚文等还没有随 Gear 的字体，画成缺字框；收哪些由维护者定。
- UAX 14 的规则停在 Unicode 17.0（go-text v0.3.5），18.0 新改的 30 种情形照旧规则断。
- 带区比一页还高时截到一页，不跨页续排。
- 只收 TrueType 轮廓的字体；项目自带的 CFF（OTF）字体要先转成 TrueType（textshape 的子集化收 CFF，但慢四倍半，随 Gear 的字体用不到）。
- PDF/A 还没有做：要 XMP 元数据、sRGB 的输出意图，并且不能显示 .notdef（缺字框要自己画）；没有 veraPDF 核对过就不声明。
- 排版走 WebAssembly：`TestBoundedMemory`（两万行加十万行，含编译模块）从 3.65 秒降到 2.8 秒，仍比 ferroreport 原生（十万行 0.48 秒）慢几倍；同样的文字与样式还会重排。
- 大数据现在在请求的 JSON 里（契约的上限二十万行）；怎样不经 JSON 交来大量的行，与 dataprep 的第 2 个问题是同一件事，还没有定。

## 版本

Go 1.27.5；gearkit go v0.10.0；go-text/typesetting v0.3.5；harfrust 0.16.2、ICU4X 2.4.0（`typeset.wasm`，Rust 1.99.1）；Unicode 18.0；cldr-json 48.0.0。

## 许可证

Apache-2.0。`typeset/internal/bidi` 拷自 go-text/typesetting v0.3.5（Unlicense OR BSD-3-Clause，`typeset/internal/bidi/LICENSE.txt`），它的表由 UCD 18.0 生成（Unicode-3.0）；`typeset/testdata/harfbuzz` 是 HarfBuzz 测试集里的 aots（Apache-2.0，Adobe）与 text-rendering-tests（Apache-2.0，Unicode；Noto 字体 OFL-1.1）；`typeset/testdata/unicode` 是 Unicode 18.0.0 的测试文件（Unicode-3.0，`LICENSE.txt`）；`tests/sources/icu/udhr` 是 UDHR in XML 项目的《世界人权宣言》文本。`typeset.wasm` 里的 harfrust 是 MIT，ICU4X 与它的数据是 Unicode-3.0，其余的 crate 见 `data/typeset/Cargo.lock`（MIT 或 Apache-2.0）。
