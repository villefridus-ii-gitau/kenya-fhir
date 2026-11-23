// Package mapping implements a database-agnostic, bidirectional declarative
// mapping engine between arbitrary application records (maps, JSON, SQL rows,
// or NoSQL documents) and Kenya-profiled HL7 FHIR R4 resources.
//
// Mappings may be authored as concise YAML/JSON MappingSpec files or imported
// from and exported to standard HL7 FHIR R4 StructureMap resources.
//
// Supported transforms include date, datetime, lower, upper, trim, kenya_phone,
// split_name_given, split_name_family, reference, codeable_concept, coding,
// and money_kes, along with ConceptMap terminology translation and named slice
// targeting (e.g. identifier[shaNumber].value or extension[citizenship]).
package mapping
