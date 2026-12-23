# DTO 与字段转换

表头顺序、嵌入路径或 DTO 的传入方式变化时，每个值仍应绑定到原来的业务字段。

## Sub-features

- `paths` 区分匿名同名字段、遮蔽、具名内联和 notice 路径。
- `format` 覆盖 DTO 钩子、指针接收者、命名 map、日期时刻和布尔值。
- `validate` 核对校验器收到的实际类型与写回值。

## How to get to it (user POV)

- 从 `schema.New` 生成列定义，给 `Read[T]` 加 `Validate`，用 `Collect` 或 `Each` 读取。
- 分别向 `Write[T]` 和 `Write[*T]` 交付 DTO，检查调用后指针及保存结果。

## Driving it with verify

**Preconditions**　内联地址、重排表头和时间样本可读取。

```bash
.agents/skills/verify-excelizex/verify binding
```

- **定位字段**　查 `TestEmbeddedFieldBinding` 和 `TestNilInlinePointerExportReadOnly`。同名字段各自保持输入值，缺失路径导出为空，原 DTO 保持 nil。
- **转换往返**　查 `TestPointerReceiverMarshalTextWrite`、`TestNamedExtendMap` 和 `TestTimeLayoutRoundTrip`。值和指针格式一致，命名 map 可读回，指定时间布局保留时刻和偏移。
- **校验写回**　`TestValidatorGetsRowPointer` 中值行和指针行均交给校验器一个结构体指针，后续结果能看到修改。

## Gotchas

默认时间格式只保留日期。检查缺列和非法数字时分别看顶层错误和行级错误。改动提示字段还需运行 [roundtrip](roundtrip.md)。
