package tlsutil

import (
	"crypto/tls"
	"crypto/x509"
	"os"

	"google.golang.org/grpc/credentials"
)

func GetServerCreds(serviceName string) (credentials.TransportCredentials, error) {
	// Load service certificate and private key
	cert, err := tls.LoadX509KeyPair("/app/certs/"+serviceName+".crt", "/app/certs/"+serviceName+".key")
	if err != nil {
		return nil, err
	}

	// Load the CA to verify the clients connecting to server
	caCert, err := os.ReadFile("/app/certs/ca.crt")
	if err != nil {
		return nil, err
	}
	caCertPool := x509.NewCertPool()
	caCertPool.AppendCertsFromPEM(caCert)

	// Enforce strict mTLS
	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{cert},
		ClientCAs:    caCertPool,
		ClientAuth:   tls.RequireAndVerifyClientCert, // <--- THE MAGIC LINE
		MinVersion:   tls.VersionTLS13,
	}

	return credentials.NewTLS(tlsConfig), nil
}

func GetClientCreds(serviceName string, targetServiceName string) (credentials.TransportCredentials, error) {
	// Load the CA to verify the server that is being connected to
	caCert, err := os.ReadFile("/app/certs/ca.crt")
	if err != nil {
		return nil, err
	}
	caCertPool := x509.NewCertPool()
	caCertPool.AppendCertsFromPEM(caCert)

	// Load service certificate to present to the server
	clientCert, err := tls.LoadX509KeyPair("/app/certs/"+serviceName+".crt", "/app/certs/"+serviceName+".key")
	if err != nil {
		return nil, err
	}

	// Enforce mTLS
	tlsConfig := &tls.Config{
		RootCAs:      caCertPool,
		ServerName:   targetServiceName,
		Certificates: []tls.Certificate{clientCert},
		MinVersion:   tls.VersionTLS13,
	}

	return credentials.NewTLS(tlsConfig), nil
}
