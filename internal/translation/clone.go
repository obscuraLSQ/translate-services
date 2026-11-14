package translation

// CloneResponse 为共享调用的每个接收方复制可变字段，避免修改结果影响其他请求或异步缓存写入。
func CloneResponse(response *Response) *Response {
	if response == nil {
		return nil
	}
	clone := *response
	clone.Sentences = append([]Sentence(nil), response.Sentences...)
	clone.Dict = append([]Dictionary(nil), response.Dict...)
	for i := range clone.Dict {
		clone.Dict[i].Entry = append([]DictEntry(nil), response.Dict[i].Entry...)
		for j := range clone.Dict[i].Entry {
			clone.Dict[i].Entry[j].ReverseTranslation = append([]string(nil), response.Dict[i].Entry[j].ReverseTranslation...)
		}
	}
	if response.Spell != nil {
		spell := *response.Spell
		clone.Spell = &spell
	}
	if response.LDResult != nil {
		ld := *response.LDResult
		ld.Srclangs = append([]string(nil), response.LDResult.Srclangs...)
		ld.SrclangsConfidences = append([]float64(nil), response.LDResult.SrclangsConfidences...)
		clone.LDResult = &ld
	}
	clone.AlternativeTranslations = append([]AlternativeTranslation(nil), response.AlternativeTranslations...)
	for i := range clone.AlternativeTranslations {
		clone.AlternativeTranslations[i].Alternative = append([]Alternative(nil), response.AlternativeTranslations[i].Alternative...)
	}
	if response.Examples != nil {
		examples := *response.Examples
		examples.Examples = append([]Example(nil), response.Examples.Examples...)
		for i := range examples.Examples {
			if original := response.Examples.Examples[i].LabelInfo; original != nil {
				label := *original
				label.Subject = append([]string(nil), original.Subject...)
				examples.Examples[i].LabelInfo = &label
			}
		}
		clone.Examples = &examples
	}
	return &clone
}
