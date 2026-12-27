package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strconv"
	"time"
)

type remoteRoute struct {
	Mode   string `json:"mode"`
	Origin string `json:"origin"`
	Label  string `json:"label"`
}

func remoteRoutes(port int) []remoteRoute {
	routes := []remoteRoute{}
	interfaces, _ := net.Interfaces()
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, addr := range addrs {
			ip, _, err := net.ParseCIDR(addr.String())
			if err == nil && ip.To4() != nil && ip.IsPrivate() {
				routes = append(routes, remoteRoute{"lan", "https://" + net.JoinHostPort(ip.String(), strconv.Itoa(port)), iface.Name + " · " + ip.String()})
			}
		}
	}
	return routes
}

type remoteTLS struct{ Cert, Key []byte }

func (pair *remoteTLS) config(ip net.IP) (*tls.Config, string, error) {
	if len(pair.Cert) == 0 {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, "", err
		}
		serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
		if err != nil {
			return nil, "", err
		}
		now := time.Now()
		template := &x509.Certificate{SerialNumber: serial, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(365 * 24 * time.Hour), IPAddresses: []net.IP{ip}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
		pair.Cert, err = x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
		if err != nil {
			return nil, "", err
		}
		pair.Key, err = x509.MarshalECPrivateKey(key)
		if err != nil {
			return nil, "", err
		}
	}
	key, err := x509.ParseECPrivateKey(pair.Key)
	if err != nil {
		return nil, "", err
	}
	cert, err := x509.ParseCertificate(pair.Cert)
	if err != nil || cert.VerifyHostname(ip.String()) != nil || !time.Now().Before(cert.NotAfter) {
		return nil, "", errors.New("局域网证书已失效，请重新配对")
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{{Certificate: [][]byte{pair.Cert}, PrivateKey: key}}}, fmt.Sprintf("%X", sha256.Sum256(pair.Cert)), nil
}
