package validation

// Schema files are byte-for-byte extracts of the GIB UBL-TR 1.2.1 ZIP pinned in
// docs/delegation/fiscal-validation-feasibility-20261111.md.
const SchemaArchiveSHA256 = "cb583941b8a8a239c59902c6bc455c0f75d48f2bb81d7d3fbe1ae827f981f7db"
const SchemaManifestSHA256 = "8287ba5f9d924fc26c6a07b7ab528a39f9badbb44c70b91462da6e9b8917b478"
const EngineVersion = "github.com/knroy/go-xml@v1.8.1"

// Bump whenever local parsing/validation policy changes verdict semantics.
const PolicyVersion = "kapsora-invoice-xsd-v1"

var schemaHashes = map[string]string{
	"common/CCTS_CCT_SchemaModule-2.1.xsd":            "dd546e4809df86b6445589f69f0d6c9df162840ae386574ddfc1da7638103e15",
	"common/UBL-CommonAggregateComponents-2.1.xsd":    "186085d67e0daf5bbe78427259ee3df15b3043bd6676b50b0652d264e10bed91",
	"common/UBL-CommonBasicComponents-2.1.xsd":        "9e7eb96aaba1bf2092c52d3ccb8c881a710cc48111c568e3eae29746dd6b1cab",
	"common/UBL-CommonExtensionComponents-2.1.xsd":    "1829b0a0dd61589edf59f400cd299e59edd42a6b33360026956f52aed4f83a74",
	"common/UBL-CommonSignatureComponents-2.1.xsd":    "4fa9e2370100040fe14c43e135ef77e2eb66b21cb8dbfc2ffb8d82ae991fe92e",
	"common/UBL-ExtensionContentDataType-2.1.xsd":     "fcee77a11870208e6377ea6311b9f2a050bca24bdad8606ea02d71e9f9e72f8d",
	"common/UBL-QualifiedDataTypes-2.1.xsd":           "7dcb156e610239c97ae70940cf4653b88e48c3595bf5f56a2204a32e2893e6cf",
	"common/UBL-SignatureAggregateComponents-2.1.xsd": "9234c2ca48dbfa9a22a786112bb075c5922a305170920eaab1e3c04fa0b7344b",
	"common/UBL-SignatureBasicComponents-2.1.xsd":     "0fbe2d7afff0c1e11164b8ec83e13f18801021c3c87e390a9d76f9cf862f6a64",
	"common/UBL-UnqualifiedDataTypes-2.1.xsd":         "09052d406b4293e2a5f9c2bfee6df10ad4d8d5f0b36e24a6349d7f7936d89eb6",
	"common/UBL-XAdESv132-2.1.xsd":                    "a4f726bcf8cc3f7d9ffa4dab99e005535a8e8b60dced1e5d94578d2e05afa96e",
	"common/UBL-XAdESv141-2.1.xsd":                    "3f9d50cd07e6ee9b81adfe198e43bed5ee945995511c13a41b4f07667d619625",
	"common/UBL-xmldsig-core-schema-2.1.xsd":          "101909c9f06456d61ddcc4fb982f1d40dc357b439f393b1a2eb46e42acd60809",
	"maindoc/UBL-Invoice-2.1.xsd":                     "b68a25ae3d99435f4e4a39809939183dc8b5d687aeebf2d023f4d4c2a436749e",
}
