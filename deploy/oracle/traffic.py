"""Publish the primary VNIC's UTC month-to-date totals using the OCI instance identity."""
import json
import time
import urllib.request
from datetime import datetime, timedelta, timezone
from pathlib import Path

import oci


def metadata(path):
    request = urllib.request.Request("http://169.254.169.254/opc/v2/" + path,
                                     headers={"Authorization": "Bearer Oracle"})
    with urllib.request.urlopen(request, timeout=5) as response:
        return json.load(response)


def collect():
    compartment = metadata("instance/")["compartmentId"]
    vnic = metadata("vnics/")[0]["vnicId"]
    signer = oci.auth.signers.InstancePrincipalsSecurityTokenSigner()
    client = oci.monitoring.MonitoringClient({}, signer=signer, timeout=(5, 15))
    # Leave two minutes for OCI to publish the most recent samples.
    end = datetime.now(timezone.utc).replace(second=0, microsecond=0) - timedelta(minutes=2)
    hour = end.replace(minute=0)
    start = hour.replace(day=1, hour=0)
    snapshot = {"since": start.isoformat(), "updatedAt": end.isoformat(), "partial": False}
    for field, metric in (("outbound", "VnicToNetworkBytes"), ("inbound", "VnicFromNetworkBytes")):
        total = 0
        # OCI timestamps mark interval ends. Use whole hours, then finish with minutes.
        for left, right, interval, step in ((start, hour, "1h", 3600), (hour, end, "1m", 60)):
            if left == right:
                continue
            query = oci.monitoring.models.SummarizeMetricsDataDetails(
                namespace="oci_vcn", start_time=left, end_time=right, resolution=interval,
                query=f'{metric}[{interval}]{{resourceId = "{vnic}"}}.sum()')
            series, = client.summarize_metrics_data(compartment, query).data
            points = [p for p in series.aggregated_datapoints if left < p.timestamp <= right]
            if not points:
                raise ValueError("No traffic data")
            if len(points) * step != (right - left).total_seconds():
                snapshot["partial"] = True
            total += sum(p.value for p in points)
        snapshot[field] = int(total)
    temp = Path("/data/traffic.tmp")
    temp.write_text(json.dumps(snapshot))
    temp.replace("/data/traffic.json")


if __name__ == "__main__":
    while True:
        try:
            collect()
        except Exception as error:
            # Retain the last successful sample and keep SDK request details out of logs.
            print("OCI traffic update failed:", type(error).__name__, getattr(error, "code", ""))
        time.sleep(900)
