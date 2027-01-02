<?php
// Der HTTP-Weg zur Bank (JanuaPort/januaport#2386).
//
// Warum nicht der CurlHttpClient der Bibliothek? Er wirft fuer JEDEN Fehlschlag
// dieselbe Klasse: abgerissene Verbindung, HTTP-Fehlerstatus und ungueltiges
// Zertifikat sind nicht zu unterscheiden. Einen neuen Versuch darf aber nur der
// reine Verbindungsabbruch ausloesen. Alles andere bleibt wie dort.

declare(strict_types=1);

use EbicsApi\Ebics\Contracts\HttpClientInterface;
use EbicsApi\Ebics\Exceptions\TimeoutEbicsException;
use EbicsApi\Ebics\Models\Http\Request;
use EbicsApi\Ebics\Models\Http\Response;
use EbicsApi\Ebics\Services\HttpClient;

final class EbicsBankVerbindung extends HttpClient implements HttpClientInterface
{
    public function post(string $url, Request $request): Response
    {
        $ch = curl_init($url);
        if ($ch === false) {
            throw new RuntimeException('cURL laesst sich nicht starten.');
        }

        curl_setopt_array($ch, [
            CURLOPT_TIMEOUT        => EBICS_ANFRAGE_FRIST,
            CURLOPT_HTTPHEADER     => ['Content-Type: ' . self::CONTENT_TYPE],
            CURLOPT_POST           => true,
            CURLOPT_POSTFIELDS     => $request->getContent(),
            CURLOPT_RETURNTRANSFER => true,
            CURLOPT_FAILONERROR    => true,
        ]);

        $inhalt = curl_exec($ch);
        $nummer = curl_errno($ch);

        // PRETRANSFER_TIME bleibt 0, solange Verbindung und TLS nicht stehen.
        if (ebicsIstVerbindungsabbruch($nummer, curl_getinfo($ch, CURLINFO_PRETRANSFER_TIME) > 0)) {
            throw new EbicsVerbindungsFehler($nummer, (string)curl_strerror($nummer));
        }

        if (!is_string($inhalt)) {
            throw new TimeoutEbicsException(sprintf(
                'Keine brauchbare Antwort der Bank (Frist %d s): %s',
                EBICS_ANFRAGE_FRIST,
                curl_error($ch)
            ));
        }

        return $this->createResponse($inhalt);
    }
}
