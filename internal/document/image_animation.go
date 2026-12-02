package document

import "encoding/binary"

func gifAnimated(data []byte) bool {
	const headerSize = 13
	const imageDescriptorSize = 10
	if len(data) < headerSize {
		return false
	}
	firstBlock := headerSize + gifColorTableSize(data[10])
	if firstBlock > len(data) {
		return false
	}
	data = data[firstBlock:]
	seenImage := false
	for len(data) >= 2 {
		switch data[0] {
		case 0x21: // Extension introducer and label.
			data = gifSkipSubBlocks(data[2:])
		case 0x2c: // Image separator and descriptor fields.
			if len(data) < imageDescriptorSize {
				return false
			}
			if seenImage {
				return true
			}
			seenImage = true
			// Skip the local color table and the LZW minimum code size byte.
			imageData := imageDescriptorSize + gifColorTableSize(data[9]) + 1
			if imageData > len(data) {
				return false
			}
			data = gifSkipSubBlocks(data[imageData:])
		default: // Trailer or unrecognized block.
			return false
		}
	}
	return false
}

func gifColorTableSize(flags byte) int {
	if flags&0x80 != 0 {
		return 3 << (1 + (flags & 7))
	}
	return 0
}

func gifSkipSubBlocks(data []byte) []byte {
	for len(data) > 0 {
		length := int(data[0])
		if length == 0 {
			return data[1:]
		}
		if length >= len(data) {
			return nil
		}
		data = data[1+length:]
	}
	return nil
}

func pngAnimated(data []byte) bool {
	const signatureSize = 8
	const chunkOverhead = 12 // Length, type, and CRC fields.
	if len(data) < signatureSize {
		return false
	}
	for data = data[signatureSize:]; len(data) >= chunkOverhead; {
		size := binary.BigEndian.Uint32(data[:4])
		if uint64(size) > uint64(len(data)-chunkOverhead) {
			return false
		}
		switch string(data[4:8]) {
		case "acTL":
			return size == 8 && binary.BigEndian.Uint32(data[8:12]) > 1
		case "IDAT", "IEND":
			return false
		}
		data = data[chunkOverhead+int(size):]
	}
	return false
}
