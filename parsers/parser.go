package parsers

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/sbauer/go-rocket"
	"github.com/sbauer/go-rocket/source"
)

type replayParser struct {
	crcValidation    CRCValidationMode
	decodeNetwork    bool
	networkErrorMode NetworkErrorMode
	maxHeaderBytes   int64
	maxBodyBytes     int64
	maxNetworkBytes  int64
	propertyDepth    int
}

type sentinelError struct {
	sentinel error
	msg      string
}

func (e sentinelError) Error() string { return e.msg }
func (e sentinelError) Unwrap() error { return e.sentinel }

const maxPropertyDepth = 128

// CRCValidationMode controls when replay section CRCs are checked.
type CRCValidationMode uint8

const (
	// CRCValidationAlways checks CRCs before parsing each section.
	CRCValidationAlways CRCValidationMode = iota
	// CRCValidationNever skips CRC checks.
	CRCValidationNever
	// CRCValidationOnParseError checks a section CRC only if parsing that section fails.
	CRCValidationOnParseError
)

// ParseOptions configures replay parsing.
type ParseOptions struct {
	CRCValidation CRCValidationMode
	// DecodeNetwork decodes frames and actor replications. It is disabled by default.
	DecodeNetwork bool
	// NetworkErrorMode controls how errors during network frame decoding are handled.
	// The zero value (NetworkErrorStrict) aborts parsing and returns a nil replay on error.
	// NetworkErrorBestEffort returns the parsed replay with any complete frames decoded
	// before the failure alongside the network error. Has no effect when DecodeNetwork is false.
	NetworkErrorMode NetworkErrorMode
	// MaxHeaderBytes caps the serialized header section size in bytes before
	// buffering it. Zero disables the limit.
	MaxHeaderBytes int64
	// MaxBodyBytes caps the serialized body section size in bytes before
	// buffering it. Zero disables the limit.
	MaxBodyBytes int64
	// MaxNetworkBytes caps the serialized network stream copy allocated while
	// parsing the body. Because the outer body buffer is read first for CRC
	// validation, callers wanting to bound initial body buffering should also
	// set MaxBodyBytes. Zero disables the limit.
	MaxNetworkBytes int64
}

type headerData struct {
	HeaderSize      int32
	CRC             uint32
	EngineVersion   uint32
	LicenseeVersion uint32
}

// Parse processes a replay from a source.Source using default options.
// New code can use ParseFile, ParseBytes, or ParseReader directly.
func Parse(dataSource source.Source) (*rocket.Replay, error) {
	return ParseWithOptions(dataSource, ParseOptions{})
}

// ParseFile parses a replay from a file path using the supplied options.
// The file is streamed directly so MaxHeaderBytes and MaxBodyBytes stop reads
// before buffering an oversized outer section (MaxNetworkBytes is checked once
// the body buffer is parsed and bounds the separate network stream copy).
func ParseFile(fileName string, options ParseOptions) (*rocket.Replay, error) {
	if err := validateParseOptions(options); err != nil {
		return nil, err
	}
	file, err := os.Open(fileName)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return ParseReader(file, options)
}

// ParseBytes parses a replay from an in-memory byte slice using the supplied options.
func ParseBytes(data []byte, options ParseOptions) (*rocket.Replay, error) {
	return ParseReader(bytes.NewReader(data), options)
}

// ParseReader parses a replay from an io.Reader using the supplied options.
// Outer section limits (MaxHeaderBytes and MaxBodyBytes) stop reads before
// buffering a rejected section; MaxNetworkBytes bounds the separate network
// stream copy after the body buffer is read.
func ParseReader(reader io.Reader, options ParseOptions) (*rocket.Replay, error) {
	if err := validateParseOptions(options); err != nil {
		return nil, err
	}
	if reader == nil {
		return nil, errors.New("reader is nil")
	}
	parser := &replayParser{
		crcValidation:    options.CRCValidation,
		decodeNetwork:    options.DecodeNetwork,
		networkErrorMode: options.NetworkErrorMode,
		maxHeaderBytes:   options.MaxHeaderBytes,
		maxBodyBytes:     options.MaxBodyBytes,
		maxNetworkBytes:  options.MaxNetworkBytes,
	}
	return parser.parseFile(reader)
}

// ParseWithOptions processes a replay from a source.Source using the supplied options.
// New code can use ParseFile, ParseBytes, or ParseReader directly.
func ParseWithOptions(dataSource source.Source, options ParseOptions) (*rocket.Replay, error) {
	if err := validateParseOptions(options); err != nil {
		return nil, err
	}
	if dataSource == nil {
		return nil, errors.New("source is nil")
	}

	if err := dataSource.Error(); err != nil {
		return nil, err
	}

	reader := dataSource.Reader()
	if reader == nil {
		return nil, errors.New("source reader is nil")
	}

	return ParseReader(reader, options)
}

func validateParseOptions(options ParseOptions) error {
	if options.CRCValidation > CRCValidationOnParseError {
		return fmt.Errorf("invalid CRC validation mode: %d", options.CRCValidation)
	}
	if options.NetworkErrorMode > NetworkErrorBestEffort {
		return fmt.Errorf("invalid network error mode: %d", options.NetworkErrorMode)
	}
	if options.MaxHeaderBytes < 0 {
		return fmt.Errorf("negative MaxHeaderBytes: %d", options.MaxHeaderBytes)
	}
	if options.MaxBodyBytes < 0 {
		return fmt.Errorf("negative MaxBodyBytes: %d", options.MaxBodyBytes)
	}
	if options.MaxNetworkBytes < 0 {
		return fmt.Errorf("negative MaxNetworkBytes: %d", options.MaxNetworkBytes)
	}
	return nil
}

func (parser *replayParser) parseFile(reader io.Reader) (*rocket.Replay, error) {
	replay := rocket.NewReplay()

	headerSize, err := readCount(reader)
	if err != nil {
		return nil, fmt.Errorf("header size: %w", err)
	}
	if parser.maxHeaderBytes > 0 && int64(headerSize) > parser.maxHeaderBytes {
		return nil, fmt.Errorf("header size %d exceeds limit %d", headerSize, parser.maxHeaderBytes)
	}

	headerCRC, err := readUInt32(reader)
	if err != nil {
		return nil, fmt.Errorf("header CRC: %w", err)
	}

	headerBytes, err := read(reader, int64(headerSize))
	if err != nil {
		return nil, fmt.Errorf("header data: %w", err)
	}
	if parser.crcValidation == CRCValidationAlways {
		if err := validateCRC("header", headerCRC, headerBytes); err != nil {
			return nil, err
		}
	}

	headerReader := bytes.NewReader(headerBytes)
	headerInfo := &headerData{HeaderSize: headerSize, CRC: headerCRC}
	if err := parser.parseHeader(headerReader, replay, headerInfo); err != nil {
		if crcErr := parser.headerCRCErrorOnParseFailure(headerCRC, headerBytes, err); crcErr != nil {
			return nil, crcErr
		}
		return nil, fmt.Errorf("header: %w", err)
	}

	properties, orderedProperties, err := parser.parseProperties(headerReader, replay)
	if err != nil {
		if crcErr := parser.headerCRCErrorOnParseFailure(headerCRC, headerBytes, err); crcErr != nil {
			return nil, crcErr
		}
		return nil, fmt.Errorf("header properties: %w", err)
	}

	replay.Properties = properties
	replay.OrderedProperties = orderedProperties
	if err := parser.parseBody(reader, replay); err != nil {
		return nil, fmt.Errorf("body: %w", err)
	}

	if parser.decodeNetwork {
		frames, err := DecodeNetworkWithOptions(replay, NetworkDecodeOptions{
			ErrorMode: parser.networkErrorMode,
		})
		if err != nil {
			if parser.networkErrorMode == NetworkErrorBestEffort {
				replay.Frames = frames
				return replay, fmt.Errorf("network: %w", err)
			}
			return nil, fmt.Errorf("network: %w", err)
		}
		replay.Frames = frames
	}

	return replay, nil
}

func (parser *replayParser) headerCRCErrorOnParseFailure(expected uint32, data []byte, parseErr error) error {
	if parser.crcValidation != CRCValidationOnParseError {
		return nil
	}
	if err := validateCRC("header", expected, data); err != nil {
		return fmt.Errorf("%w (header parsing failed: %v)", err, parseErr)
	}
	return nil
}

func (parser *replayParser) parseBody(reader io.Reader, replay *rocket.Replay) error {
	bodyParser := &bodyParser{
		crcValidation:   parser.crcValidation,
		maxBodyBytes:    parser.maxBodyBytes,
		maxNetworkBytes: parser.maxNetworkBytes,
	}
	result, err := bodyParser.parse(reader)

	if err != nil {
		return err
	}

	replay.DebugData = result.debugData
	replay.Keyframes = result.keyframes
	replay.Levels = result.levels
	replay.NetworkData = result.networkData
	replay.Names = result.names
	replay.Objects = result.objects
	replay.Packages = result.packages
	replay.Tickmarks = result.tickmarks
	replay.ClassIndices = result.classIndices
	replay.NetCache = result.netCache

	return nil
}

func (parser *replayParser) parseProperties(reader io.Reader, replay *rocket.Replay) (map[string]*rocket.Property, []*rocket.Property, error) {
	if parser.propertyDepth >= maxPropertyDepth {
		return nil, nil, fmt.Errorf("property nesting exceeds %d levels", maxPropertyDepth)
	}
	parser.propertyDepth++
	defer func() { parser.propertyDepth-- }()

	properties := make(map[string]*rocket.Property)
	orderedProperties := make([]*rocket.Property, 0)

	for {
		prop, err := parser.parseProperty(reader, replay)

		if err != nil {
			return nil, nil, err
		}

		if prop == nil {
			break
		}

		properties[prop.Name] = prop
		orderedProperties = append(orderedProperties, prop)
	}

	return properties, orderedProperties, nil
}

func (parser *replayParser) parseProperty(reader io.Reader, replay *rocket.Replay) (*rocket.Property, error) {
	name, initialError := readIdentifier(reader)

	if initialError != nil {
		return nil, initialError
	}

	if name == "None" {
		return nil, nil
	}

	typeName, typeNameError := readIdentifier(reader)

	if typeNameError != nil {
		return nil, fmt.Errorf("property %q type: %w", name, typeNameError)
	}

	// Rocket League writes a property byte size and array index here, but
	// stored lengths are unreliable across replay versions (Boxcars likewise
	// ignores them), so they are consumed without enforcing or skipping by size.
	if _, err := readUInt32(reader); err != nil {
		return nil, fmt.Errorf("property %q size: %w", name, err)
	}
	if _, err := readUInt32(reader); err != nil {
		return nil, fmt.Errorf("property %q index: %w", name, err)
	}

	var err error
	prop := &rocket.Property{
		Name: name,
		Type: typeName,
	}

	switch typeName {
	case "ArrayProperty":
		prop.Groups, err = parser.parsePropertyGroups(reader, replay)
	case "StructProperty":
		var structName string
		structName, err = readIdentifier(reader)
		if err == nil {
			var fields map[string]*rocket.Property
			var orderedFields []*rocket.Property
			fields, orderedFields, err = parser.parseProperties(reader, replay)
			if err == nil {
				prop.Value = rocket.StructProperty{Name: structName, Fields: fields, OrderedFields: orderedFields}
			}
		}
	default:
		legacy := replay != nil && replay.HeaderInfo != nil &&
			replay.HeaderInfo.EngineVersion == 0 && replay.HeaderInfo.LicenseeVersion == 0
		prop.Value, err = parser.parsePropertyValue(reader, typeName, legacy)
	}

	if err != nil {
		return nil, fmt.Errorf("property %q: %w", name, err)
	}

	return prop, nil
}

func (parser *replayParser) parsePropertyGroups(reader io.Reader, replay *rocket.Replay) ([]*rocket.PropertyGroup, error) {
	totalGroups, err := readCount(reader)
	if err != nil {
		return nil, err
	}

	groups := make([]*rocket.PropertyGroup, 0)
	for index := int32(0); index < totalGroups; index++ {
		group := &rocket.PropertyGroup{}
		group.Properties, group.OrderedProperties, err = parser.parseProperties(reader, replay)
		if err != nil {
			return nil, fmt.Errorf("group %d: %w", index, err)
		}
		groups = append(groups, group)
	}

	return groups, nil
}

func (parser *replayParser) parsePropertyValue(reader io.Reader, typeName string, legacy bool) (interface{}, error) {
	switch typeName {
	case "IntProperty":
		return readInt32(reader)
	case "StrProperty", "NameProperty":
		return readString(reader)
	case "FloatProperty":
		return readFloat32(reader)
	case "ByteProperty":
		if legacy {
			return readString(reader)
		}
		first, err := readIdentifier(reader)
		if err != nil {
			return nil, err
		}

		if first == "None" {
			return readByte(reader)
		}
		if first == "OnlinePlatform_Steam" || first == "OnlinePlatform_PS4" {
			return first, nil
		}

		second, err := readIdentifier(reader)
		if err != nil {
			return nil, err
		}
		return first + "|" + second, nil
	case "BoolProperty":
		if legacy {
			var value [4]byte
			if _, err := io.ReadFull(reader, value[:]); err != nil {
				return false, err
			}
			return value[0] != 0, nil
		}
		value, err := readByte(reader)
		return value != 0, err
	case "QWordProperty":
		return readUInt64(reader)
	default:
		return nil, errors.New("unknown property type: " + typeName)
	}
}

func (parser *replayParser) parseHeader(reader io.Reader, replay *rocket.Replay, headerInfo *headerData) error {
	var (
		netVersion uint32
		err        error
	)

	if headerInfo.EngineVersion, err = readUInt32(reader); err != nil {
		return err
	}
	if headerInfo.EngineVersion > math.MaxInt32 {
		return fmt.Errorf("engine version out of range: %d", headerInfo.EngineVersion)
	}
	if headerInfo.LicenseeVersion, err = readUInt32(reader); err != nil {
		return err
	}
	if headerInfo.LicenseeVersion > math.MaxInt32 {
		return fmt.Errorf("licensee version out of range: %d", headerInfo.LicenseeVersion)
	}

	if headerInfo.supportsNetVersion() {
		if netVersion, err = readUInt32(reader); err != nil {
			return err
		}
		if netVersion > math.MaxInt32 {
			return fmt.Errorf("network version out of range: %d", netVersion)
		}
	}

	className, err := readString(reader)
	if err != nil {
		return err
	}

	replay.HeaderInfo = &rocket.ReplayHeader{
		HeaderSize:      headerInfo.HeaderSize,
		CRC:             headerInfo.CRC,
		EngineVersion:   int(headerInfo.EngineVersion),
		LicenseeVersion: int(headerInfo.LicenseeVersion),
		NetVersion:      int(netVersion),
		ClassName:       className,
	}

	return nil
}

func (info *headerData) supportsNetVersion() bool {
	return info.EngineVersion > 865 && info.LicenseeVersion > 17
}

func readString(reader io.Reader) (string, error) {
	return readReplayString(reader, false)
}

func readIdentifier(reader io.Reader) (string, error) {
	return readReplayString(reader, true)
}

func readReplayString(reader io.Reader, identifier bool) (string, error) {
	stringLength, err := readInt32(reader)
	if err != nil {
		return "", err
	}
	if stringLength == 0 {
		return "", nil
	}

	size := int64(stringLength)
	if size < 0 {
		size *= -2
	}

	data, err := read(reader, size)
	if err != nil {
		return "", err
	}

	if stringLength < 0 {
		if data[len(data)-2] != 0 || data[len(data)-1] != 0 {
			return "", errors.New("unterminated UTF-16 string")
		}

		units := make([]uint16, (len(data)-2)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(data[i*2:])
		}
		for i := 0; i < len(units); i++ {
			switch {
			case units[i] >= 0xd800 && units[i] <= 0xdbff:
				if i+1 >= len(units) || units[i+1] < 0xdc00 || units[i+1] > 0xdfff {
					return "", errors.New("invalid UTF-16 surrogate pair")
				}
				i++
			case units[i] >= 0xdc00 && units[i] <= 0xdfff:
				return "", errors.New("invalid UTF-16 surrogate pair")
			}
		}
		return string(utf16.Decode(units)), nil
	}

	if data[len(data)-1] != 0 {
		return "", errors.New("unterminated string")
	}
	data = data[:len(data)-1]
	if identifier {
		if !utf8.Valid(data) {
			return "", errors.New("invalid UTF-8 identifier")
		}
		return string(data), nil
	}

	return decodeWindows1252(data), nil
}

func decodeWindows1252(data []byte) string {
	var controls = [...]rune{
		0x20ac, 0x0081, 0x201a, 0x0192, 0x201e, 0x2026, 0x2020, 0x2021,
		0x02c6, 0x2030, 0x0160, 0x2039, 0x0152, 0x008d, 0x017d, 0x008f,
		0x0090, 0x2018, 0x2019, 0x201c, 0x201d, 0x2022, 0x2013, 0x2014,
		0x02dc, 0x2122, 0x0161, 0x203a, 0x0153, 0x009d, 0x017e, 0x0178,
	}

	var result strings.Builder
	result.Grow(len(data))
	for _, value := range data {
		switch {
		case value < 0x80:
			result.WriteByte(value)
		case value < 0xa0:
			result.WriteRune(controls[value-0x80])
		default:
			result.WriteRune(rune(value))
		}
	}
	return result.String()
}

const maxDirectReadAlloc = 64 * 1024

func remainingBytes(reader io.Reader) (int, bool) {
	switch r := reader.(type) {
	case *bytes.Reader:
		return r.Len(), true
	case *bytes.Buffer:
		return r.Len(), true
	case *strings.Reader:
		return r.Len(), true
	case bitByteReader:
		return r.Len(), true
	default:
		return 0, false
	}
}

func read(reader io.Reader, numberOfBytes int64) ([]byte, error) {
	if numberOfBytes < 0 {
		return nil, fmt.Errorf("negative byte count: %d", numberOfBytes)
	}
	if numberOfBytes > int64(int(^uint(0)>>1)) {
		return nil, fmt.Errorf("byte count too large: %d", numberOfBytes)
	}
	if remaining, ok := remainingBytes(reader); ok {
		if int64(remaining) < numberOfBytes {
			return nil, io.ErrUnexpectedEOF
		}
		data := make([]byte, numberOfBytes)
		if _, err := io.ReadFull(reader, data); err != nil {
			if err == io.EOF {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, err
		}
		return data, nil
	}
	if numberOfBytes <= maxDirectReadAlloc {
		data := make([]byte, numberOfBytes)
		var total int
		for total < len(data) {
			n, err := reader.Read(data[total:])
			total += n
			if err != nil {
				if err == io.EOF {
					if total == len(data) {
						return data, nil
					}
					return nil, io.ErrUnexpectedEOF
				}
				return nil, err
			}
		}
		return data, nil
	}

	data, err := io.ReadAll(io.LimitReader(reader, numberOfBytes))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != numberOfBytes {
		return nil, io.ErrUnexpectedEOF
	}

	return data, nil
}

func readByte(reader io.Reader) (byte, error) {
	var buf [1]byte
	if _, err := io.ReadFull(reader, buf[:]); err != nil {
		return 0, err
	}
	return buf[0], nil
}

func readCount(reader io.Reader) (int32, error) {
	count, err := readInt32(reader)
	if err != nil {
		return 0, err
	}
	if count < 0 {
		return 0, fmt.Errorf("negative size or count: %d", count)
	}
	return count, nil
}

func readInt32(reader io.Reader) (int32, error) {
	value, err := readUInt32(reader)
	return int32(value), err
}

func readUInt32(reader io.Reader) (uint32, error) {
	var buf [4]byte
	if _, err := io.ReadFull(reader, buf[:]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(buf[:]), nil
}

func readUInt64(reader io.Reader) (uint64, error) {
	var buf [8]byte
	if _, err := io.ReadFull(reader, buf[:]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(buf[:]), nil
}

func readFloat32(reader io.Reader) (float32, error) {
	bits, err := readUInt32(reader)
	if err != nil {
		return 0, err
	}
	return math.Float32frombits(bits), nil
}

func parseStringList(reader io.Reader) ([]string, error) {
	listSize, err := readCount(reader)

	if err != nil {
		return nil, err
	}

	list := make([]string, 0)

	for index := int32(0); index < listSize; index++ {
		objectName, err := readString(reader)

		if err != nil {
			return nil, fmt.Errorf("string %d: %w", index, err)
		}

		list = append(list, objectName)
	}

	return list, nil
}

var replayCRCTable = func() [256]uint32 {
	var table [256]uint32
	for i := range table {
		crc := uint32(i) << 24
		for bit := 0; bit < 8; bit++ {
			if crc&0x80000000 != 0 {
				crc = crc<<1 ^ 0x04c11db7
			} else {
				crc <<= 1
			}
		}
		table[i] = crc
	}
	return table
}()

func replayCRC32(data []byte) uint32 {
	crc := uint32(0x10340dfe)
	for _, value := range data {
		crc = crc<<8 ^ replayCRCTable[byte(crc>>24)^value]
	}
	return crc ^ 0xffffffff
}

func validateCRC(section string, expected uint32, data []byte) error {
	actual := replayCRC32(data)
	if actual != expected {
		return &rocket.CRCMismatchError{
			Section:  section,
			Stored:   expected,
			Computed: actual,
		}
	}
	return nil
}
