package oauth2

import (
	"auth-server/internal"
	"auth-server/internal/model"
	"fmt"
)

func LoadJWTConfig() error {
	var keys []model.JWTKey
	for i := range internal.AuthServerConfig.JWT {
		keyConfig := &internal.AuthServerConfig.JWT[i]
		switch keyConfig.Alg {
		case "RS256":
			sec, err := keyConfig.ResolveSecret("")
			if err != nil {
				return err
			}
			privateKey, err := internal.ParseRSAPrivateKeyPEM(sec)
			if err != nil {
				return fmt.Errorf("parse RS256 private key for kid %q: %w", keyConfig.Kid, err)
			}
			keyConfig.Sec = sec
			keys = append(keys, &model.RSAKey{KeyID: keyConfig.Kid, PublicKey: &privateKey.PublicKey, PrivateKey: privateKey})
		case "HS512":
			sec, err := keyConfig.ResolveSecret("")
			if err != nil {
				return err
			}
			keyConfig.Sec = sec
			keys = append(keys, &model.HMACKey{KeyID: keyConfig.Kid, Secret: []byte(sec)})
		default:
			return fmt.Errorf("unknown alg: %s", keyConfig.Alg)
		}
	}
	JWTKeys = keys
	return nil
}

var JWTKeys []model.JWTKey
