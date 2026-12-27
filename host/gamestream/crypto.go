//go:build cgo

package gamestream

/*
#include <stdbool.h>
#include <stdlib.h>
#include "PlatformCrypto.h"

struct evp_cipher_ctx_st { int unused; };
*/
import "C"

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"unsafe"
)

// The library's cryptography (src/PlatformCrypto.c) written over Go's, so nothing else has to be linked in. It has no
// replay window: here the other end is always the service on this same PC.

func bytesAt(p *C.uchar, n C.int) []byte { return unsafe.Slice((*byte)(unsafe.Pointer(p)), int(n)) }

func gcm(key *C.uchar, keyLen, ivLen C.int) (cipher.AEAD, error) {
	b, err := aes.NewCipher(bytesAt(key, keyLen))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithNonceSize(b, int(ivLen))
}

//export PltCreateCryptoContext
func PltCreateCryptoContext(windows C.uchar) C.PPLT_CRYPTO_CONTEXT {
	return C.PPLT_CRYPTO_CONTEXT(C.calloc(1, C.sizeof_PLT_CRYPTO_CONTEXT))
}

//export PltDestroyCryptoContext
func PltDestroyCryptoContext(ctx C.PPLT_CRYPTO_CONTEXT) { C.free(unsafe.Pointer(ctx)) }

//export PltEncryptMessage
func PltEncryptMessage(ctx C.PPLT_CRYPTO_CONTEXT, algorithm, flags C.int, key *C.uchar, keyLen C.int, iv *C.uchar, ivLen C.int,
	tag *C.uchar, tagLen C.int, in *C.uchar, inLen C.int, out *C.uchar, outLen *C.int) C.bool {
	if algorithm != C.ALGORITHM_AES_GCM || tagLen != 16 {
		return false // CBC is only for services older than ours
	}
	a, err := gcm(key, keyLen, ivLen)
	if err != nil {
		return false
	}
	sealed := a.Seal(nil, bytesAt(iv, ivLen), bytesAt(in, inLen), nil)
	copy(bytesAt(out, inLen), sealed)
	copy(bytesAt(tag, tagLen), sealed[inLen:])
	*outLen = inLen
	return true
}

//export PltDecryptMessage
func PltDecryptMessage(ctx C.PPLT_CRYPTO_CONTEXT, algorithm, flags C.int, window C.uchar, sequence C.uint, key *C.uchar, keyLen C.int, iv *C.uchar, ivLen C.int,
	tag *C.uchar, tagLen C.int, in *C.uchar, inLen C.int, out *C.uchar, outLen *C.int) C.bool {
	var plain []byte
	if algorithm == C.ALGORITHM_AES_GCM {
		a, err := gcm(key, keyLen, ivLen)
		if err != nil || tagLen != 16 {
			return false
		}
		if plain, err = a.Open(nil, bytesAt(iv, ivLen), append(append([]byte{}, bytesAt(in, inLen)...), bytesAt(tag, tagLen)...), nil); err != nil {
			return false
		}
	} else { // sound: AES-CBC, a whole message at a time
		b, err := aes.NewCipher(bytesAt(key, keyLen))
		if err != nil || inLen <= 0 || inLen%16 != 0 || ivLen != 16 {
			return false
		}
		plain = make([]byte, inLen)
		cipher.NewCBCDecrypter(b, bytesAt(iv, ivLen)).CryptBlocks(plain, bytesAt(in, inLen))
		pad := int(plain[len(plain)-1])
		if pad < 1 || pad > 16 {
			return false
		}
		plain = plain[:len(plain)-pad]
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(out)), len(plain)), plain)
	*outLen = C.int(len(plain))
	return true
}

//export PltGenerateRandomData
func PltGenerateRandomData(data *C.uchar, n C.int) C.bool {
	_, err := rand.Read(bytesAt(data, n))
	return C.bool(err == nil)
}

//export PltSecureZero
func PltSecureZero(p unsafe.Pointer, n C.size_t) { clear(unsafe.Slice((*byte)(p), int(n))) }
