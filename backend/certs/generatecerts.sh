#!/bin/bash
set -e

echo "Generating Root CA..."
openssl genrsa -out ca.key 4096
openssl req -new -x509 -days 3650 -key ca.key -out ca.crt -subj "/CN=FileSify-CA"

echo "Generating Service Certificates..."
for service in api-gateway user-service data-storage-service notification-service mail-service; do
    echo "Generating cert for $service..."
    openssl genrsa -out $service.key 2048
    openssl req -new -key $service.key -out $service.csr -subj "/CN=$service"
    openssl x509 -req -in $service.csr -CA ca.crt -CAkey ca.key -CAcreateserial -out $service.crt -days 365 -extfile san.cnf -extensions v3_req
done

rm -f *.csr ca.srl
echo "All certificates generated successfully!"