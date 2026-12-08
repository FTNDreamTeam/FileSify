package tlsutil

import (
	"crypto/tls"
	"crypto/x509"
	"os"

	"google.golang.org/grpc/credentials"
)

func GetServerCreds(serviceName string) (credentials.TransportCredentials, error) {
	cert, err := tls.LoadX509KeyPair("/app/certs/"+serviceName+".crt", "/app/certs/"+serviceName+".key")
	if err != nil {
		return nil, err
	}
	return credentials.NewServerTLSFromCert(&cert), nil
}

func GetClientCreds(serviceName string) (credentials.TransportCredentials, error) {
	caCert, err := os.ReadFile("/app/certs/ca.crt")
	if err != nil {
		return nil, err
	}
	caCertPool := x509.NewCertPool()
	caCertPool.AppendCertsFromPEM(caCert)

	return credentials.NewTLS(&tls.Config{
		RootCAs:    caCertPool,
		ServerName: serviceName,
	}), nil
}
